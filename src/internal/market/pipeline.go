package market

import (
	"context"
	"sync"
)

// runBounded executes fn across items with at most workers concurrent goroutines,
// preserving item index order in the returned slices.
func runBounded[T, R any](
	ctx context.Context,
	items []T,
	workers int,
	fn func(context.Context, T) (R, error),
) ([]R, []error, error) {
	results := make([]R, len(items))
	errs := make([]error, len(items))
	if len(items) == 0 {
		return results, errs, ctx.Err()
	}
	if workers <= 0 {
		workers = 1
	}
	if workers > len(items) {
		workers = len(items)
	}
	if workers == 1 {
		for i, item := range items {
			if err := ctx.Err(); err != nil {
				return results, errs, err
			}
			results[i], errs[i] = fn(ctx, item)
		}
		return results, errs, ctx.Err()
	}

	jobs := make(chan int, len(items))
	for i := range items {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for idx := range jobs {
				if ctx.Err() != nil {
					return
				}
				results[idx], errs[idx] = fn(ctx, items[idx])
			}
		})
	}
	wg.Wait()
	return results, errs, ctx.Err()
}

type namedSource[T any] struct {
	label string
	fn    func(context.Context) (T, error)
}

func fetchWithFallback[T any](
	ctx context.Context,
	sources []namedSource[T],
	isValid func(T) bool,
) (T, string, []error, error) {
	var zero T
	errs := make([]error, len(sources))
	for i, src := range sources {
		if err := ctx.Err(); err != nil {
			return zero, "", errs, err
		}
		val, err := src.fn(ctx)
		if err == nil && (isValid == nil || isValid(val)) {
			return val, src.label, errs, nil
		}
		errs[i] = err
		if ctx.Err() != nil {
			return zero, "", errs, ctx.Err()
		}
	}
	return zero, "", errs, nil
}
