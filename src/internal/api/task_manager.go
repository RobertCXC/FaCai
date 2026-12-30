package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/RobertCXC/FaCai/src/internal/db"
	"github.com/RobertCXC/FaCai/src/internal/screener"
)

const (
	taskStatusRunning   = "running"
	taskStatusCompleted = "completed"
	taskStatusFailed    = "failed"
	taskStatusCancelled = "cancelled"

	maxTaskLogs       = 100
	maxFinishedTasks  = 50
	sseSubscriberBuf  = 64
	sseKeepAliveEvery = 15 * time.Second
)

// ErrTaskConflict indicates another screening task already holds the single active slot.
var ErrTaskConflict = errors.New("已有选股任务正在运行，请等待完成或先点击「取消任务」。")

// TaskStatus matches Python TaskStatusResponse JSON shape.
type TaskStatus struct {
	TaskID         string         `json:"task_id"`
	Market         string         `json:"market"`
	Strategy       string         `json:"strategy"`
	IsBatch        bool           `json:"is_batch"`
	Strategies     []string       `json:"strategies"`
	Status         string         `json:"status"`
	Stage          string         `json:"stage"`
	Progress       float64        `json:"progress"`
	Done           int            `json:"done"`
	Total          int            `json:"total"`
	Kept           int            `json:"kept"`
	ElapsedSec     float64        `json:"elapsed_sec"`
	RunID          *int64         `json:"run_id"`
	BatchID        *int64         `json:"batch_id"`
	RunIDs         []int64        `json:"run_ids"`
	StrategyCounts map[string]int `json:"strategy_counts"`
	Error          *string        `json:"error"`
	Logs           []string       `json:"logs"`
}

type taskEntry struct {
	seq            uint64
	taskID         string
	market         string
	strategy       string
	isBatch        bool
	strategies     []string
	status         string
	stage          string
	progress       float64
	done           int
	total          int
	kept           int
	startedAt      time.Time
	finishedAt     *time.Time
	runID          *int64
	batchID        *int64
	runIDs         []int64
	strategyCounts map[string]int
	errMsg         *string
	logs           []string
	cancel         context.CancelFunc
}

func (e *taskEntry) snapshot(now time.Time) TaskStatus {
	end := now
	if e.finishedAt != nil {
		end = *e.finishedAt
	}
	elapsed := math.Max(0, end.Sub(e.startedAt).Seconds())
	elapsed = math.RoundToEven(elapsed*10) / 10

	logsCopy := make([]string, 0)
	if len(e.logs) > 0 {
		start := 0
		if len(e.logs) > maxTaskLogs {
			start = len(e.logs) - maxTaskLogs
		}
		logsCopy = append(logsCopy, e.logs[start:]...)
	}

	stratsCopy := make([]string, len(e.strategies))
	copy(stratsCopy, e.strategies)

	runIDsCopy := make([]int64, len(e.runIDs))
	copy(runIDsCopy, e.runIDs)

	countsCopy := make(map[string]int, len(e.strategyCounts))
	maps.Copy(countsCopy, e.strategyCounts)

	return TaskStatus{
		TaskID:         e.taskID,
		Market:         e.market,
		Strategy:       e.strategy,
		IsBatch:        e.isBatch,
		Strategies:     stratsCopy,
		Status:         e.status,
		Stage:          e.stage,
		Progress:       e.progress,
		Done:           e.done,
		Total:          e.total,
		Kept:           e.kept,
		ElapsedSec:     elapsed,
		RunID:          cloneInt64Ptr(e.runID),
		BatchID:        cloneInt64Ptr(e.batchID),
		RunIDs:         runIDsCopy,
		StrategyCounts: countsCopy,
		Error:          cloneStringPtr(e.errMsg),
		Logs:           logsCopy,
	}
}

// TaskManager enforces a global single-active-task slot with context cancellation and buffered SSE broadcast.
type TaskManager struct {
	mu                sync.Mutex
	rootCtx           context.Context
	db                *db.DB
	provider          screener.MarketProvider
	wednesdayProvider screener.WednesdayProvider
	tuesdayProvider   screener.TuesdayProvider
	shanghaiLoc       *time.Location
	tasks             map[string]*taskEntry
	activeTaskID      string
	nextSeq           uint64
	maxHistoryTasks   int
	subscribers       map[string]map[chan TaskStatus]struct{}
	wg                sync.WaitGroup
}

// SetWednesdayProvider injects the data provider for「周三见」tasks.
func (m *TaskManager) SetWednesdayProvider(p screener.WednesdayProvider) {
	m.mu.Lock()
	m.wednesdayProvider = p
	m.mu.Unlock()
}

// SetTuesdayProvider injects the data provider for「周二见」tasks.
func (m *TaskManager) SetTuesdayProvider(p screener.TuesdayProvider) {
	m.mu.Lock()
	m.tuesdayProvider = p
	m.mu.Unlock()
}

// NewTaskManager constructs a TaskManager bound to rootCtx (e.g. server signal ctx or desktop bgCtx).
func NewTaskManager(rootCtx context.Context, database *db.DB, provider screener.MarketProvider, shanghaiLoc *time.Location) *TaskManager {
	if rootCtx == nil {
		rootCtx = context.Background()
	}
	if shanghaiLoc == nil {
		shanghaiLoc = time.FixedZone("CST", 8*3600)
	}
	return &TaskManager{
		rootCtx:     rootCtx,
		db:          database,
		provider:    provider,
		shanghaiLoc:     shanghaiLoc,
		tasks:           make(map[string]*taskEntry),
		maxHistoryTasks: maxFinishedTasks,
		subscribers:     make(map[string]map[chan TaskStatus]struct{}),
	}
}

// Wait blocks until all background task goroutines have exited (useful in tests and shutdown).
func (m *TaskManager) Wait() {
	m.wg.Wait()
}

// GetActiveTask returns the currently running task status, or nil if idle.
func (m *TaskManager) GetActiveTask() *TaskStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.activeTaskID == "" {
		return nil
	}
	e := m.tasks[m.activeTaskID]
	if e == nil || e.status != taskStatusRunning {
		return nil
	}
	snap := e.snapshot(time.Now())
	return &snap
}

// GetTask returns the status of taskID, or nil if not found.
func (m *TaskManager) GetTask(taskID string) *TaskStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.tasks[taskID]
	if e == nil {
		return nil
	}
	snap := e.snapshot(time.Now())
	return &snap
}

// CancelTask signals cancellation to a running task and returns its latest status (nil if not found).
func (m *TaskManager) CancelTask(taskID string) *TaskStatus {
	m.mu.Lock()
	e := m.tasks[taskID]
	if e == nil {
		m.mu.Unlock()
		return nil
	}
	var cancel context.CancelFunc
	if e.status == taskStatusRunning {
		cancel = e.cancel
		e.logs = append(e.logs, "[系统] 已收到取消指令，正在安全停止任务...")
		if len(e.logs) > maxTaskLogs*2 {
			e.logs = append([]string(nil), e.logs[len(e.logs)-maxTaskLogs:]...)
		}
	}
	snap := e.snapshot(time.Now())
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	m.broadcast(taskID)
	return &snap
}

// Subscribe attaches a buffered listener channel seeded with the current task snapshot.
// Returns (nil, nil) if taskID does not exist.
func (m *TaskManager) Subscribe(taskID string) (<-chan TaskStatus, func()) {
	m.mu.Lock()
	e := m.tasks[taskID]
	if e == nil {
		m.mu.Unlock()
		return nil, nil
	}
	ch := make(chan TaskStatus, sseSubscriberBuf)
	ch <- e.snapshot(time.Now())
	if e.status == taskStatusRunning {
		if m.subscribers[taskID] == nil {
			m.subscribers[taskID] = make(map[chan TaskStatus]struct{})
		}
		m.subscribers[taskID][ch] = struct{}{}
	} else {
		close(ch)
	}
	m.mu.Unlock()

	unsub := func() {
		m.mu.Lock()
		if subs := m.subscribers[taskID]; subs != nil {
			delete(subs, ch)
		}
		m.mu.Unlock()
	}
	return ch, unsub
}

func (m *TaskManager) broadcast(taskID string) {
	m.mu.Lock()
	e := m.tasks[taskID]
	if e == nil {
		m.mu.Unlock()
		return
	}
	snap := e.snapshot(time.Now())
	terminal := e.status != taskStatusRunning
	subs := make([]chan TaskStatus, 0, len(m.subscribers[taskID]))
	for ch := range m.subscribers[taskID] {
		subs = append(subs, ch)
	}
	if terminal {
		delete(m.subscribers, taskID)
	}
	m.mu.Unlock()

	for _, ch := range subs {
		select {
		case ch <- snap:
		default:
			// Drop oldest buffered event to avoid blocking screening workers.
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- snap:
			default:
			}
		}
		if terminal {
			close(ch)
		}
	}
}

func (m *TaskManager) reserveTaskSlotLocked(market, strategy string, isBatch bool, strategies []string, cancel context.CancelFunc) (*taskEntry, error) {
	if m.activeTaskID != "" {
		if active := m.tasks[m.activeTaskID]; active != nil && active.status == taskStatusRunning {
			return nil, ErrTaskConflict
		}
	}
	id, err := newTaskID()
	if err != nil {
		return nil, err
	}
	counts := make(map[string]int, len(strategies))
	for _, s := range strategies {
		counts[s] = 0
	}
	m.nextSeq++
	e := &taskEntry{
		seq:            m.nextSeq,
		taskID:         id,
		market:         market,
		strategy:       strategy,
		isBatch:        isBatch,
		strategies:     slices.Clone(strategies),
		status:         taskStatusRunning,
		stage:          "初始化",
		startedAt:      time.Now(),
		runIDs:         []int64{},
		strategyCounts: counts,
		logs:           []string{},
		cancel:         cancel,
	}
	m.tasks[id] = e
	m.activeTaskID = id
	m.pruneFinishedTasksLocked()
	return e, nil
}

func (m *TaskManager) pruneFinishedTasksLocked() {
	limit := m.maxHistoryTasks
	if limit <= 0 {
		limit = maxFinishedTasks
	}
	var finished []*taskEntry
	for _, entry := range m.tasks {
		if entry == nil || entry.status == taskStatusRunning || entry.taskID == m.activeTaskID {
			continue
		}
		finished = append(finished, entry)
	}
	if len(finished) <= limit {
		return
	}
	slices.SortFunc(finished, func(a, b *taskEntry) int {
		var ta, tb time.Time
		if a.finishedAt != nil {
			ta = *a.finishedAt
		} else {
			ta = a.startedAt
		}
		if b.finishedAt != nil {
			tb = *b.finishedAt
		} else {
			tb = b.startedAt
		}
		if ta.Before(tb) {
			return -1
		}
		if ta.After(tb) {
			return 1
		}
		if a.seq < b.seq {
			return -1
		}
		if a.seq > b.seq {
			return 1
		}
		return 0
	})
	evictCount := len(finished) - limit
	for i := range evictCount {
		old := finished[i]
		delete(m.tasks, old.taskID)
		delete(m.subscribers, old.taskID)
	}
}

// StartSingleTask validates parameters and starts a single-strategy screening task in the background.
func (m *TaskManager) StartSingleTask(market string, ashareParams *screener.AShareParams, usParams *screener.USParams) (*TaskStatus, error) {
	var (
		strategy string
		ap       screener.AShareParams
		up       screener.USParams
	)
	switch market {
	case screener.MarketAShare:
		if ashareParams != nil {
			ap = *ashareParams
		} else {
			ap = screener.DefaultAShareParams()
		}
		if ap.Strategy == "" {
			ap.Strategy = screener.DefaultStrategy
		}
		if err := validateAShareParams(&ap); err != nil {
			return nil, err
		}
		strategy = ap.Strategy
	case screener.MarketUS:
		if usParams != nil {
			up = *usParams
		} else {
			up = screener.DefaultUSParams()
		}
		if up.Strategy == "" {
			up.Strategy = screener.DefaultStrategy
		}
		if err := validateUSParams(&up); err != nil {
			return nil, err
		}
		strategy = up.Strategy
	default:
		return nil, fmt.Errorf("不支持的市场类型：%s（仅支持 ashare 或 us）", market)
	}

	if _, err := screener.ResolveStrategies(market, []string{strategy}); err != nil {
		return nil, err
	}

	taskCtx, cancel := context.WithCancel(m.rootCtx)
	m.mu.Lock()
	e, err := m.reserveTaskSlotLocked(market, strategy, false, []string{strategy}, cancel)
	if err != nil {
		m.mu.Unlock()
		cancel()
		return nil, err
	}
	snap := e.snapshot(time.Now())
	m.mu.Unlock()

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer cancel()
		m.runSingleWorker(taskCtx, e, ap, up)
	}()
	return &snap, nil
}

func (m *TaskManager) runSingleWorker(ctx context.Context, e *taskEntry, ap screener.AShareParams, up screener.USParams) {
	emit := func(stage string, progress float64, done, total, kept int, logLine string) {
		m.mu.Lock()
		e.stage = stage
		if progress > e.progress {
			e.progress = math.Min(100, progress)
		}
		if total > 0 {
			e.total = total
		}
		if done > 0 || total > 0 {
			if done > e.done {
				e.done = done
			}
		}
		e.kept = kept
		e.strategyCounts[e.strategy] = kept
		if logLine != "" {
			ts := time.Now().In(m.shanghaiLoc).Format("15:04:05")
			e.logs = append(e.logs, fmt.Sprintf("[%s] %s", ts, logLine))
			if len(e.logs) > maxTaskLogs*2 {
				e.logs = append([]string(nil), e.logs[len(e.logs)-maxTaskLogs:]...)
			}
		}
		m.mu.Unlock()
		m.broadcast(e.taskID)
	}

	var (
		out *screener.RunOutput
		err error
	)
	if e.market == screener.MarketAShare {
		out, err = screener.RunAShareSingle(ctx, m.provider, ap, emit)
	} else {
		out, err = screener.RunUSSingle(ctx, m.provider, up, emit)
	}

	if err != nil {
		m.finishTaskWithError(e, err)
		return
	}

	var runID int64
	if m.db != nil {
		src := out.DataSource
		var srcPtr *string
		if src != "" {
			srcPtr = &src
		}
		pCtx, pCancel := m.persistContext()
		runID, err = m.db.CreateRun(pCtx, db.RunCreateInput{
			Market:        out.Market,
			Strategy:      out.Strategy,
			Status:        taskStatusCompleted,
			Params:        out.Params,
			Stats:         out.Stats,
			FunnelSteps:   toDBFunnelSteps(out.FunnelSteps),
			PatternCounts: toDBPatternCounts(out.PatternCounts),
			DataSource:    srcPtr,
			DurationSec:   out.DurationSec,
			Results:       out.Results,
		})
		pCancel()
		if err != nil {
			m.finishTaskWithError(e, fmt.Errorf("保存运行结果失败: %w", err))
			return
		}
	}

	now := time.Now()
	m.mu.Lock()
	e.status = taskStatusCompleted
	e.stage = "已完成"
	e.progress = 100
	e.kept = len(out.Results)
	e.strategyCounts[e.strategy] = len(out.Results)
	if runID > 0 {
		e.runID = &runID
		e.runIDs = []int64{runID}
	}
	e.finishedAt = &now
	if m.activeTaskID == e.taskID {
		m.activeTaskID = ""
	}
	m.pruneFinishedTasksLocked()
	m.mu.Unlock()
	m.broadcast(e.taskID)
}

// StartBatchTask validates and starts a multi-strategy batch screening task with shared fetch & dedup.
func (m *TaskManager) StartBatchTask(market string, strategies []string, ashareParams *screener.AShareParams, usParams *screener.USParams) (*TaskStatus, error) {
	if market != screener.MarketAShare && market != screener.MarketUS {
		return nil, fmt.Errorf("不支持的市场类型：%s（仅支持 ashare 或 us）", market)
	}
	specs, err := screener.ResolveStrategies(market, strategies)
	if err != nil {
		return nil, err
	}
	stratIDs := make([]string, len(specs))
	for i, sp := range specs {
		stratIDs[i] = sp.ID
	}

	var (
		ap screener.AShareParams
		up screener.USParams
	)
	if market == screener.MarketAShare {
		if ashareParams != nil {
			ap = *ashareParams
		} else {
			ap = screener.DefaultAShareParams()
		}
		ap.Strategy = stratIDs[0]
		if err := validateAShareParams(&ap); err != nil {
			return nil, err
		}
	} else {
		if usParams != nil {
			up = *usParams
		} else {
			up = screener.DefaultUSParams()
		}
		up.Strategy = stratIDs[0]
		if err := validateUSParams(&up); err != nil {
			return nil, err
		}
	}

	label := "batch"
	if len(stratIDs) == 1 {
		label = stratIDs[0]
	}

	taskCtx, cancel := context.WithCancel(m.rootCtx)
	m.mu.Lock()
	e, err := m.reserveTaskSlotLocked(market, label, true, stratIDs, cancel)
	if err != nil {
		m.mu.Unlock()
		cancel()
		return nil, err
	}
	snap := e.snapshot(time.Now())
	m.mu.Unlock()

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer cancel()
		m.runBatchWorker(taskCtx, e, stratIDs, ap, up)
	}()
	return &snap, nil
}

func (m *TaskManager) runBatchWorker(ctx context.Context, e *taskEntry, strategies []string, ap screener.AShareParams, up screener.USParams) {
	emit := func(stage string, progress float64, done, total, kept int, logLine string, strategyCounts map[string]int) {
		m.mu.Lock()
		e.stage = stage
		if progress > e.progress {
			e.progress = math.Min(100, progress)
		}
		if total > 0 {
			e.total = total
		}
		if done > 0 || total > 0 {
			e.done = done
		}
		e.kept = kept
		if strategyCounts != nil {
			maps.Copy(e.strategyCounts, strategyCounts)
		}
		if logLine != "" {
			ts := time.Now().In(m.shanghaiLoc).Format("15:04:05")
			e.logs = append(e.logs, fmt.Sprintf("[%s] %s", ts, logLine))
			if len(e.logs) > maxTaskLogs*2 {
				e.logs = append([]string(nil), e.logs[len(e.logs)-maxTaskLogs:]...)
			}
		}
		m.mu.Unlock()
		m.broadcast(e.taskID)
	}

	var (
		out *screener.BatchOutput
		err error
	)
	if e.market == screener.MarketAShare {
		out, err = screener.RunAShareBatch(ctx, m.provider, strategies, ap, emit)
	} else {
		out, err = screener.RunUSBatch(ctx, m.provider, strategies, up, emit)
	}
	if err != nil {
		m.finishTaskWithError(e, err)
		return
	}

	finalCounts := make(map[string]int, len(out.Runs))
	uniqueSyms := make(map[string]struct{})
	runInputs := make([]db.RunCreateInput, 0, len(out.Runs))
	srcStr := out.DataSource
	var srcPtr *string
	if srcStr != "" {
		srcPtr = &srcStr
	}

	for _, r := range out.Runs {
		finalCounts[r.Strategy] = len(r.Results)
		for _, row := range r.Results {
			if code, ok := row["code"].(string); ok && code != "" {
				uniqueSyms[strings.ToUpper(code)] = struct{}{}
			} else if sym, ok := row["symbol"].(string); ok && sym != "" {
				uniqueSyms[strings.ToUpper(sym)] = struct{}{}
			}
		}
		rSrc := r.DataSource
		var rSrcPtr *string
		if rSrc != "" {
			rSrcPtr = &rSrc
		}
		runInputs = append(runInputs, db.RunCreateInput{
			Market:        r.Market,
			Strategy:      r.Strategy,
			Status:        taskStatusCompleted,
			Params:        r.Params,
			Stats:         r.Stats,
			FunnelSteps:   toDBFunnelSteps(r.FunnelSteps),
			PatternCounts: toDBPatternCounts(r.PatternCounts),
			DataSource:    rSrcPtr,
			DurationSec:   r.DurationSec,
			Results:       r.Results,
		})
	}

	var (
		batchID int64
		runIDs  []int64
	)
	if m.db != nil {
		pCtx, pCancel := m.persistContext()
		batchID, runIDs, err = m.db.CreateBatch(pCtx, db.BatchCreateInput{
			Market:      out.Market,
			Strategies:  out.Strategies,
			Status:      taskStatusCompleted,
			Params:      out.Params,
			DataSource:  srcPtr,
			DurationSec: out.DurationSec,
			Runs:        runInputs,
		})
		pCancel()
		if err != nil {
			m.finishTaskWithError(e, fmt.Errorf("保存批量结果失败: %w", err))
			return
		}
	}

	now := time.Now()
	m.mu.Lock()
	e.status = taskStatusCompleted
	e.stage = "已完成"
	e.progress = 100
	e.kept = len(uniqueSyms)
	e.strategyCounts = finalCounts
	if batchID > 0 {
		e.batchID = &batchID
	}
	if runIDs == nil {
		runIDs = []int64{}
	}
	e.runIDs = runIDs
	if len(runIDs) > 0 {
		first := runIDs[0]
		e.runID = &first
	}
	e.finishedAt = &now
	if m.activeTaskID == e.taskID {
		m.activeTaskID = ""
	}
	m.pruneFinishedTasksLocked()
	m.mu.Unlock()
	m.broadcast(e.taskID)
}

// StartWednesdayTask validates parameters and starts a「周三见」background task on the single active slot.
func (m *TaskManager) StartWednesdayTask(params screener.WednesdayParams) (*TaskStatus, error) {
	if params.Workers == 0 {
		params.Workers = screener.WednesdayDefaultWorkers
	}
	if params.Workers < 1 || params.Workers > screener.WednesdayMaxWorkers {
		return nil, fmt.Errorf("workers 必须在 [1, %d] 范围内", screener.WednesdayMaxWorkers)
	}
	if params.TopN == 0 {
		params.TopN = screener.WednesdayTopN
	}
	if params.TopN < 1 || params.TopN > screener.WednesdayMaxTopN {
		return nil, fmt.Errorf("top_n 必须在 [1, %d] 范围内", screener.WednesdayMaxTopN)
	}

	taskCtx, cancel := context.WithCancel(m.rootCtx)
	m.mu.Lock()
	wedProv := m.wednesdayProvider
	if wedProv == nil {
		m.mu.Unlock()
		cancel()
		return nil, errors.New("周三见数据源未初始化")
	}
	e, err := m.reserveTaskSlotLocked(screener.MarketAShare, "wednesday_see", false, []string{"wednesday_see"}, cancel)
	if err != nil {
		m.mu.Unlock()
		cancel()
		return nil, err
	}
	snap := e.snapshot(time.Now())
	m.mu.Unlock()

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer cancel()
		m.runWednesdayWorker(taskCtx, wedProv, e, params)
	}()
	return &snap, nil
}

func (m *TaskManager) runWednesdayWorker(ctx context.Context, wedProv screener.WednesdayProvider, e *taskEntry, params screener.WednesdayParams) {
	emit := func(stage string, progress float64, done, total, kept int, logLine string) {
		m.mu.Lock()
		e.stage = stage
		if progress > e.progress {
			e.progress = math.Min(100, progress)
		}
		if total > 0 {
			e.total = total
		}
		if done > 0 || total > 0 {
			if done > e.done {
				e.done = done
			}
		}
		e.kept = kept
		if logLine != "" {
			ts := time.Now().In(m.shanghaiLoc).Format("15:04:05")
			e.logs = append(e.logs, fmt.Sprintf("[%s] %s", ts, logLine))
			if len(e.logs) > maxTaskLogs*2 {
				e.logs = append([]string(nil), e.logs[len(e.logs)-maxTaskLogs:]...)
			}
		}
		m.mu.Unlock()
		m.broadcast(e.taskID)
	}

	out, err := screener.RunWednesdayScreening(ctx, wedProv, params, emit)
	if err != nil {
		m.finishTaskWithError(e, err)
		return
	}

	var wedRunID int64
	if m.db != nil {
		srcStr := out.DataSource
		var srcPtr *string
		if srcStr != "" {
			srcPtr = &srcStr
		}
		tueAsOf := ""
		wedAsOf := ""
		if out.Window2Frozen {
			tueAsOf = "15:00"
		}
		if out.Window3Frozen {
			wedAsOf = "15:00"
		}
		pCtx, pCancel := m.persistContext()
		wedRunID, err = m.db.SaveWednesdayRun(pCtx, db.WednesdayRunInput{
			WeekMonday:         out.WeekMonday,
			PrevTradeDate:      out.PrevTradeDate,
			MonDate:            out.MonDate,
			TueDate:            out.TueDate,
			WedDate:            out.WedDate,
			TopN:               out.TopN,
			DataSource:         srcPtr,
			DurationSec:        out.DurationSec,
			FrozenAt:           out.FrozenAt,
			Stats:              out.Stats,
			AvailableWeeks:     out.AvailableWeeks,
			CandidatePool:      out.CandidatePool,
			OverlapPool:        out.OverlapPool,
			TuesdayPool:        out.TuesdayPool,
			WednesdayPool:      out.WednesdayPool,
			Window2Frozen:      out.Window2Frozen,
			Window3Frozen:      out.Window3Frozen,
			TueLastAsOfTime:    tueAsOf,
			WedLastAsOfTime:    wedAsOf,
		})
		pCancel()
		if err != nil {
			m.finishTaskWithError(e, fmt.Errorf("保存周三见结果失败: %w", err))
			return
		}
	}

	overlapCount := len(out.OverlapPool)
	now := time.Now()
	m.mu.Lock()
	e.status = taskStatusCompleted
	e.stage = "已完成"
	e.progress = 100
	e.kept = overlapCount
	e.strategyCounts["wednesday_see"] = overlapCount
	if wedRunID > 0 {
		e.runID = &wedRunID
		e.runIDs = []int64{wedRunID}
	}
	e.finishedAt = &now
	if m.activeTaskID == e.taskID {
		m.activeTaskID = ""
	}
	m.pruneFinishedTasksLocked()
	m.mu.Unlock()
	m.broadcast(e.taskID)
}

// StartTuesdayTask validates parameters and starts a「周二见」Monday candidate freeze task.
func (m *TaskManager) StartTuesdayTask(params screener.TuesdayParams) (*TaskStatus, error) {
	if params.Workers == 0 {
		params.Workers = screener.TuesdayDefaultWorkers
	}
	if params.Workers < 1 || params.Workers > screener.TuesdayMaxWorkers {
		return nil, fmt.Errorf("workers 必须在 [1, %d] 范围内", screener.TuesdayMaxWorkers)
	}
	if params.TopN == 0 {
		params.TopN = screener.TuesdayTopN
	}
	if params.TopN < 1 || params.TopN > screener.TuesdayMaxTopN {
		return nil, fmt.Errorf("top_n 必须在 [1, %d] 范围内", screener.TuesdayMaxTopN)
	}

	taskCtx, cancel := context.WithCancel(m.rootCtx)
	m.mu.Lock()
	tueProv := m.tuesdayProvider
	if tueProv == nil {
		m.mu.Unlock()
		cancel()
		return nil, errors.New("周二见数据源未初始化")
	}
	e, err := m.reserveTaskSlotLocked(screener.MarketAShare, "tuesday_see", false, []string{"tuesday_see"}, cancel)
	if err != nil {
		m.mu.Unlock()
		cancel()
		return nil, err
	}
	snap := e.snapshot(time.Now())
	m.mu.Unlock()

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer cancel()
		m.runTuesdayWorker(taskCtx, tueProv, e, params)
	}()
	return &snap, nil
}

func (m *TaskManager) runTuesdayWorker(ctx context.Context, tueProv screener.TuesdayProvider, e *taskEntry, params screener.TuesdayParams) {
	emit := func(stage string, progress float64, done, total, kept int, logLine string) {
		m.mu.Lock()
		e.stage = stage
		if progress > e.progress {
			e.progress = math.Min(100, progress)
		}
		if total > 0 {
			e.total = total
		}
		if done > 0 || total > 0 {
			if done > e.done {
				e.done = done
			}
		}
		e.kept = kept
		if logLine != "" {
			ts := time.Now().In(m.shanghaiLoc).Format("15:04:05")
			e.logs = append(e.logs, fmt.Sprintf("[%s] %s", ts, logLine))
			if len(e.logs) > maxTaskLogs*2 {
				e.logs = append([]string(nil), e.logs[len(e.logs)-maxTaskLogs:]...)
			}
		}
		m.mu.Unlock()
		m.broadcast(e.taskID)
	}

	out, err := screener.RunTuesdayFreeze(ctx, tueProv, params, emit)
	if err != nil {
		m.finishTaskWithError(e, err)
		return
	}

	var tueRunID int64
	if m.db != nil {
		srcStr := out.DataSource
		var srcPtr *string
		if srcStr != "" {
			srcPtr = &srcStr
		}
		pCtx, pCancel := m.persistContext()
		tueRunID, err = m.db.SaveTuesdayRun(pCtx, db.TuesdayRunInput{
			WeekMonday:      out.WeekMonday,
			PrevTradeDate:   out.PrevTradeDate,
			MonDate:         out.MonDate,
			TueDate:         out.TueDate,
			WedDate:         out.WedDate,
			TopN:            out.TopN,
			DataSource:      srcPtr,
			DurationSec:     out.DurationSec,
			FrozenAt:        out.FrozenAt,
			Stats:           out.Stats,
			AvailableWeeks:  out.AvailableWeeks,
			CandidatePool:   out.CandidatePool,
			Curves:          out.Curves,
			MatchedPool:     out.MatchedPool,
			Window2Frozen:   out.Window2Frozen,
			Window3Frozen:   out.Window3Frozen,
			Window3Pool:     out.Window3Pool,
			LastAsOfTime:    out.LastAsOfTime,
			WedLastAsOfTime: out.WedLastAsOfTime,
		})
		pCancel()
		if err != nil {
			m.finishTaskWithError(e, fmt.Errorf("保存周二见候选池失败: %w", err))
			return
		}
	}

	candCount := len(out.CandidatePool)
	now := time.Now()
	m.mu.Lock()
	e.status = taskStatusCompleted
	e.stage = "已完成"
	e.progress = 100
	e.kept = candCount
	e.strategyCounts["tuesday_see"] = candCount
	if tueRunID > 0 {
		e.runID = &tueRunID
		e.runIDs = []int64{tueRunID}
	}
	e.finishedAt = &now
	if m.activeTaskID == e.taskID {
		m.activeTaskID = ""
	}
	m.pruneFinishedTasksLocked()
	m.mu.Unlock()
	m.broadcast(e.taskID)
}

func (m *TaskManager) finishTaskWithError(e *taskEntry, err error) {
	now := time.Now()
	ts := now.In(m.shanghaiLoc).Format("15:04:05")
	isCancel := errors.Is(err, screener.ErrCancelled) || errors.Is(err, context.Canceled)

	m.mu.Lock()
	if isCancel {
		msg := "任务已被用户取消"
		e.status = taskStatusCancelled
		e.stage = "已取消"
		e.errMsg = &msg
		e.logs = append(e.logs, fmt.Sprintf("[%s] 任务已取消。", ts))
	} else {
		msg := err.Error()
		if msg == "" {
			msg = "未知错误"
		}
		e.status = taskStatusFailed
		e.stage = "运行失败"
		e.errMsg = &msg
		e.logs = append(e.logs, fmt.Sprintf("[%s] [错误] %s", ts, msg))
	}
	e.finishedAt = &now
	if m.activeTaskID == e.taskID {
		m.activeTaskID = ""
	}
	m.pruneFinishedTasksLocked()
	m.mu.Unlock()
	m.broadcast(e.taskID)
}

func (m *TaskManager) persistContext() (context.Context, context.CancelFunc) {
	if m.rootCtx.Err() == nil {
		return m.rootCtx, func() {}
	}
	return context.WithTimeout(context.Background(), 3*time.Second)
}

func validateAShareParams(p *screener.AShareParams) error {
	if p.MinMCap < 0 {
		return errors.New("min_mcap 不能为负数")
	}
	if p.MinAvgAmount < 0 {
		return errors.New("min_avg_amount 不能为负数")
	}
	if p.MinPrice < 0 {
		return errors.New("min_price 不能为负数")
	}
	if p.AlignDays == 0 {
		p.AlignDays = screener.DefaultAlignDays
	}
	if p.AlignDays < 1 || p.AlignDays > 60 {
		return errors.New("align_days 必须在 [1, 60] 范围内")
	}
	if p.ScanLimit < 0 || p.ScanLimit > 5000 {
		return errors.New("scan_limit 必须在 [0, 5000] 范围内")
	}
	if p.Workers == 0 {
		p.Workers = screener.DefaultWorkers
	}
	if p.Workers < 1 || p.Workers > screener.MaxWorkers {
		return fmt.Errorf("workers 必须在 [1, %d] 范围内", screener.MaxWorkers)
	}
	if p.Top < 0 || p.Top > 1000 {
		return errors.New("top 必须在 [0, 1000] 范围内")
	}
	return nil
}

func validateUSParams(p *screener.USParams) error {
	if p.Top < 0 || p.Top > 500 {
		return errors.New("top 必须在 [0, 500] 范围内")
	}
	if p.AlignDays == 0 {
		p.AlignDays = screener.DefaultAlignDays
	}
	if p.AlignDays < 1 || p.AlignDays > 60 {
		return errors.New("align_days 必须在 [1, 60] 范围内")
	}
	return nil
}

func toDBFunnelSteps(in []screener.FunnelStep) []db.FunnelStep {
	out := make([]db.FunnelStep, len(in))
	for i, s := range in {
		out[i] = db.FunnelStep{
			Name:    s.Name,
			Count:   s.Count,
			Dropped: s.Dropped,
			Note:    s.Note,
		}
	}
	return out
}

func toDBPatternCounts(in []screener.PatternCount) []db.PatternCount {
	out := make([]db.PatternCount, len(in))
	for i, p := range in {
		out[i] = db.PatternCount{
			Tag:   p.Tag,
			Count: p.Count,
		}
	}
	return out
}

func newTaskID() (string, error) {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func cloneInt64Ptr(v *int64) *int64 {
	if v == nil {
		return nil
	}
	c := *v
	return &c
}

func cloneStringPtr(v *string) *string {
	if v == nil {
		return nil
	}
	c := *v
	return &c
}
