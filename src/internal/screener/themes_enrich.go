package screener

import (
	"context"
	"fmt"
	"strings"
	"sync"
)

func fetchCoreConceptsForCodes(
	ctx context.Context,
	cp ConceptProvider,
	uniqueCodes []string,
	workers int,
	useProxy bool,
	onProgress func(done, total int),
) (map[string][]string, error) {
	conceptsByCode := make(map[string][]string, len(uniqueCodes))
	if cp == nil || len(uniqueCodes) == 0 {
		return conceptsByCode, nil
	}

	type conceptResult struct {
		code   string
		themes []string
	}

	workerCtx, cancelWorkers := context.WithCancel(ctx)
	defer cancelWorkers()

	jobs := make(chan string, len(uniqueCodes))
	for _, code := range uniqueCodes {
		jobs <- code
	}
	close(jobs)

	w := normalizeWorkers(workers)
	workerCount := min(min(WednesdayThemeMaxWorkers, w), len(uniqueCodes))
	resultsCh := make(chan conceptResult, len(uniqueCodes))
	var wg sync.WaitGroup
	for range workerCount {
		wg.Go(func() {
			for code := range jobs {
				if workerCtx.Err() != nil {
					return
				}
				raw, err := cp.FetchCoreConcepts(workerCtx, code, useProxy)
				if workerCtx.Err() != nil {
					return
				}
				if err != nil || len(raw) == 0 {
					resultsCh <- conceptResult{code: code, themes: []string{}}
					continue
				}
				// Keep a small buffer so we can still return up to 2 distinct concepts
				// after deduplicating against snapshot industry.
				filtered := FilterWednesdayConcepts(raw, DefaultWednesdayNoiseKeywords, WednesdayMaxCoreThemes+1)
				resultsCh <- conceptResult{code: code, themes: filtered}
			}
		})
	}

	go func() {
		wg.Wait()
		close(resultsCh)
	}()

	done := 0
	cancelled := false
	for res := range resultsCh {
		if ctx.Err() != nil {
			cancelWorkers()
			cancelled = true
			continue
		}
		done++
		conceptsByCode[res.code] = res.themes
		if onProgress != nil {
			onProgress(done, len(uniqueCodes))
		}
	}
	wg.Wait()
	if cancelled || ctx.Err() != nil {
		return nil, ErrCancelled
	}
	return conceptsByCode, nil
}

func applyIndustryAndCoreThemes(row map[string]any, fallbackIndustry string, rawThemes []string) {
	ind := strings.TrimSpace(fallbackIndustry)
	if existing, ok := row["industry"].(string); ok && strings.TrimSpace(existing) != "" {
		ind = strings.TrimSpace(existing)
	}
	row["industry"] = ind

	picked := make([]string, 0, WednesdayMaxCoreThemes)
	for _, t := range rawThemes {
		t = strings.TrimSpace(t)
		if t == "" || (ind != "" && t == ind) {
			continue
		}
		picked = append(picked, t)
		if len(picked) >= WednesdayMaxCoreThemes {
			break
		}
	}
	row["core_themes"] = picked
}

// EnrichAShareRowThemes attaches industry (from candidate snapshots when present)
// and filtered Eastmoney F10 core_themes (max WednesdayMaxCoreThemes = 2, deduplicated
// against industry) to final A-share screening results.
//
// Providers that do not implement ConceptProvider still receive industry and empty
// non-nil core_themes slices. Per-stock F10 errors degrade gracefully to [].
func EnrichAShareRowThemes(
	ctx context.Context,
	provider MarketProvider,
	runs []RunOutput,
	industryByCode map[string]string,
	workers int,
	useProxy bool,
	emit BatchProgressFunc,
) error {
	uniqueCodes := make([]string, 0)
	seen := make(map[string]struct{})
	for i := range runs {
		for _, row := range runs[i].Results {
			code, _ := row["code"].(string)
			code = strings.TrimSpace(code)
			if code == "" {
				continue
			}
			if _, ok := seen[code]; !ok {
				seen[code] = struct{}{}
				uniqueCodes = append(uniqueCodes, code)
			}
		}
	}

	conceptsByCode := make(map[string][]string, len(uniqueCodes))
	if cp, ok := provider.(ConceptProvider); ok && len(uniqueCodes) > 0 {
		safeBatchEmit(emit, "补全行业与主题", 96.0, 0, len(uniqueCodes), len(uniqueCodes),
			fmt.Sprintf("正在补全 %d 只命中标的的核心概念（东财 F10）...", len(uniqueCodes)),
			nil)
		var err error
		conceptsByCode, err = fetchCoreConceptsForCodes(ctx, cp, uniqueCodes, workers, useProxy, nil)
		if err != nil {
			return err
		}
	}

	for i := range runs {
		for _, row := range runs[i].Results {
			code, _ := row["code"].(string)
			code = strings.TrimSpace(code)
			applyIndustryAndCoreThemes(row, industryByCode[code], conceptsByCode[code])
		}
	}
	return nil
}

// EnrichUSRowTaxonomy attaches industry (1 translated industry label, falling back to sector)
// and core_themes (translated sector when distinct from industry, otherwise empty [])
// to final US screening results without touching pure golden-tested evaluator rows.
func EnrichUSRowTaxonomy(runs []RunOutput, candidatesBySymbol map[string]USCandidate) {
	for i := range runs {
		for _, row := range runs[i].Results {
			sym, _ := row["symbol"].(string)
			key := strings.ToUpper(strings.TrimSpace(sym))
			cand, ok := candidatesBySymbol[key]
			if !ok {
				if _, exists := row["industry"]; !exists {
					row["industry"] = ""
				}
				if _, exists := row["core_themes"]; !exists {
					row["core_themes"] = []string{}
				}
				continue
			}

			sector := strings.TrimSpace(cand.Sector)
			industry := strings.TrimSpace(cand.Industry)
			if industry == "" {
				industry = sector
			}
			row["industry"] = industry

			themes := make([]string, 0, 1)
			if sector != "" && sector != industry {
				themes = append(themes, sector)
			}
			row["core_themes"] = themes
		}
	}
}
