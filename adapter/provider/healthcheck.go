package provider

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/metacubex/mihomo/common/atomic"
	"github.com/metacubex/mihomo/common/singledo"
	"github.com/metacubex/mihomo/common/utils"
	"github.com/metacubex/mihomo/component/proxystate"
	C "github.com/metacubex/mihomo/constant"
	P "github.com/metacubex/mihomo/constant/provider"
	"github.com/metacubex/mihomo/log"

	"github.com/dlclark/regexp2"
	"golang.org/x/sync/errgroup"
)

type HealthCheckOption struct {
	URL      string
	Interval uint
}

type extraOption struct {
	expectedStatus utils.IntRanges[uint16]
	filters        map[string]struct{}
}

type HealthCheck struct {
	ctx            context.Context
	ctxCancel      context.CancelFunc
	url            string
	extra          map[string]*extraOption
	mu             sync.Mutex
	proxies        []C.Proxy
	interval       time.Duration
	lazy           bool
	expectedStatus utils.IntRanges[uint16]
	lastTouch      atomic.TypedValue[time.Time]
	singleDo       *singledo.Single[struct{}]
	timeout        time.Duration
	statusMutex    sync.RWMutex
	status         P.HealthCheckStatus
}

func (hc *HealthCheck) Status() P.HealthCheckStatus {
	hc.statusMutex.RLock()
	defer hc.statusMutex.RUnlock()
	status := hc.status
	if hc.status.StartedAt != nil {
		started := *hc.status.StartedAt
		status.StartedAt = &started
	}
	if hc.status.FinishedAt != nil {
		finished := *hc.status.FinishedAt
		status.FinishedAt = &finished
	}
	return status
}

func (hc *HealthCheck) beginStatus() {
	now := time.Now()
	hc.statusMutex.Lock()
	hc.status = P.HealthCheckStatus{Running: true, StartedAt: &now}
	hc.statusMutex.Unlock()
}

func (hc *HealthCheck) finishStatus() {
	now := time.Now()
	hc.statusMutex.Lock()
	hc.status.Running = false
	hc.status.FinishedAt = &now
	hc.statusMutex.Unlock()
}

func (hc *HealthCheck) addTasks(count int) {
	if count <= 0 {
		return
	}
	hc.statusMutex.Lock()
	hc.status.Total += count
	hc.statusMutex.Unlock()
}

func (hc *HealthCheck) taskDone(success bool) {
	hc.statusMutex.Lock()
	hc.status.Completed++
	if success {
		hc.status.Success++
	} else {
		hc.status.Failed++
	}
	hc.statusMutex.Unlock()
}

func (hc *HealthCheck) process() {
	for proxystate.Wait(hc.ctx) {
		session := proxystate.Session()
		hc.checkAutomatic()
		ticker := time.NewTicker(hc.interval)
	loop:
		for {
			select {
			case <-ticker.C:
				if !hc.lazy || time.Since(hc.lastTouch.Load()) < hc.interval {
					hc.checkAutomatic()
				}
			case <-session.Done():
				break loop
			case <-hc.ctx.Done():
				break loop
			}
		}
		ticker.Stop()
	}
}

func (hc *HealthCheck) checkAutomatic() {
	ctx, cancel := proxystate.Job(hc.ctx)
	defer cancel()
	hc.checkContext(ctx)
}

func (hc *HealthCheck) setProxies(proxies []C.Proxy) {
	hc.mu.Lock()
	defer hc.mu.Unlock()
	hc.proxies = proxies
}

func (hc *HealthCheck) registerHealthCheckTask(url string, expectedStatus utils.IntRanges[uint16], filter string, interval uint) {
	url = strings.TrimSpace(url)
	if len(url) == 0 || url == hc.url {
		log.Debugln("ignore invalid health check url: %s", url)
		return
	}

	hc.mu.Lock()
	defer hc.mu.Unlock()

	// if the provider has not set up health checks, then modify it to be the same as the group's interval
	if hc.interval == 0 {
		hc.interval = time.Duration(interval) * time.Second
	}

	if hc.extra == nil {
		hc.extra = make(map[string]*extraOption)
	}

	// prioritize the use of previously registered configurations, especially those from provider
	if _, ok := hc.extra[url]; ok {
		// provider default health check does not set filter
		if url != hc.url && len(filter) != 0 {
			splitAndAddFiltersToExtra(filter, hc.extra[url])
		}

		log.Debugln("health check url: %s exists", url)
		return
	}

	option := &extraOption{filters: map[string]struct{}{}, expectedStatus: expectedStatus}
	splitAndAddFiltersToExtra(filter, option)
	hc.extra[url] = option
}

func splitAndAddFiltersToExtra(filter string, option *extraOption) {
	filter = strings.TrimSpace(filter)
	if len(filter) != 0 {
		for _, regex := range strings.Split(filter, "`") {
			regex = strings.TrimSpace(regex)
			if len(regex) != 0 {
				option.filters[regex] = struct{}{}
			}
		}
	}
}

func (hc *HealthCheck) auto() bool {
	return hc.interval != 0
}

func (hc *HealthCheck) touch() {
	hc.lastTouch.Store(time.Now())
}

func (hc *HealthCheck) check() {
	hc.checkContext(hc.ctx)
}

func (hc *HealthCheck) checkContext(ctx context.Context) {
	hc.mu.Lock()
	proxies := hc.proxies
	hc.mu.Unlock()
	if len(proxies) == 0 || ctx.Err() != nil {
		return
	}

	_, _, _ = hc.singleDo.Do(func() (struct{}, error) {
		hc.beginStatus()
		defer hc.finishStatus()
		id := utils.NewUUIDV4().String()
		log.Debugln("Start New Health Checking {%s}", id)
		b := new(errgroup.Group)
		b.SetLimit(10)

		// execute default health check
		option := &extraOption{filters: nil, expectedStatus: hc.expectedStatus}
		hc.execute(ctx, proxies, b, hc.url, id, option)

		// execute extra health check
		if len(hc.extra) != 0 {
			for url, option := range hc.extra {
				hc.execute(ctx, proxies, b, url, id, option)
			}
		}
		_ = b.Wait()
		log.Debugln("Finish A Health Checking {%s}", id)
		return struct{}{}, nil
	})
}

func (hc *HealthCheck) execute(parent context.Context, proxies []C.Proxy, b *errgroup.Group, url, uid string, option *extraOption) {
	url = strings.TrimSpace(url)
	if len(url) == 0 {
		log.Debugln("Health Check has been skipped due to testUrl is empty, {%s}", uid)
		return
	}

	var filterReg *regexp2.Regexp
	var expectedStatus utils.IntRanges[uint16]
	if option != nil {
		expectedStatus = option.expectedStatus
		if len(option.filters) != 0 {
			filters := make([]string, 0, len(option.filters))
			for filter := range option.filters {
				filters = append(filters, filter)
			}

			filterReg = regexp2.MustCompile(strings.Join(filters, "|"), regexp2.None)
		}
	}

	targets := make([]C.Proxy, 0, len(proxies))
	for _, proxy := range proxies {
		// skip proxies that do not require health check
		if filterReg != nil {
			if match, _ := filterReg.MatchString(proxy.Name()); !match {
				continue
			}
		}
		targets = append(targets, proxy)
	}
	hc.addTasks(len(targets))
	for _, proxy := range targets {
		p := proxy
		b.Go(func() error {
			ctx, cancel := context.WithTimeout(parent, hc.timeout)
			defer cancel()
			if ctx.Err() != nil {
				return nil
			}
			log.Debugln("Health Checking, proxy: %s, url: %s, id: {%s}", p.Name(), url, uid)
			delay, err := p.URLTest(ctx, url, expectedStatus)
			hc.taskDone(err == nil && delay > 0)
			log.Debugln("Health Checked, proxy: %s, url: %s, alive: %t, delay: %d ms uid: {%s}", p.Name(), url, p.AliveForTestUrl(url), p.LastDelayForTestUrl(url), uid)
			return nil
		})
	}
}

func (hc *HealthCheck) close() {
	hc.ctxCancel()
}

func NewHealthCheck(proxies []C.Proxy, url string, timeout uint, interval uint, lazy bool, expectedStatus utils.IntRanges[uint16]) *HealthCheck {
	if url == "" {
		expectedStatus = nil
		interval = 0
	}
	if timeout == 0 {
		timeout = 5000
	}
	ctx, cancel := context.WithCancel(context.Background())

	return &HealthCheck{
		ctx:            ctx,
		ctxCancel:      cancel,
		proxies:        proxies,
		url:            url,
		timeout:        time.Duration(timeout) * time.Millisecond,
		extra:          map[string]*extraOption{},
		interval:       time.Duration(interval) * time.Second,
		lazy:           lazy,
		expectedStatus: expectedStatus,
		singleDo:       singledo.NewSingle[struct{}](time.Second),
	}
}
