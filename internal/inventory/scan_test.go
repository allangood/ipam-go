package inventory

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"ipam/internal/scanner"
)

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestScanRecordsResults(t *testing.T) {
	e := newTestEnv(t)
	sub, _ := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "192.168.1.0/24", ScanEnabled: true})
	e.sweep.results = []scanner.Result{
		{IP: netip.MustParseAddr("192.168.1.3"), RTT: 1500 * time.Microsecond},
		{IP: netip.MustParseAddr("10.9.9.9"), RTT: time.Millisecond}, // outside the subnet: ignored by the fake
	}
	run, err := e.svc.ScanSubnet(ctx, sub.ID, "manual")
	if err != nil || run.AliveCount != 1 || run.Trigger != "manual" || run.FinishedAt == nil || run.Error != "" {
		t.Fatalf("run: %+v, %v", run, err)
	}
	hosts, _ := e.st.ListHosts(ctx, sub.ID)
	if len(hosts) != 1 || hosts[0].IP != "192.168.1.3" || !hosts[0].Alive || *hosts[0].LastRTTMs != 1.5 {
		t.Fatalf("hosts: %+v", hosts)
	}
}

func TestConcurrentScansShareOneSweep(t *testing.T) {
	e := newTestEnv(t)
	sub, _ := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "192.168.1.0/24"})
	e.sweep.gate = make(chan struct{})
	var wg sync.WaitGroup
	ids := make([]int64, 2)
	for i := range ids {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			run, err := e.svc.ScanSubnet(ctx, sub.ID, "manual")
			if err != nil {
				t.Errorf("scan %d: %v", i, err)
			}
			ids[i] = run.ID
		}(i)
	}
	waitFor(t, func() bool { return e.sweep.callCount() == 1 })
	waitFor(t, func() bool { // the second caller has joined the running scan
		e.svc.scanMu.Lock()
		defer e.svc.scanMu.Unlock()
		c := e.svc.scans[sub.ID]
		return c != nil && c.waiters == 1
	})
	close(e.sweep.gate)
	wg.Wait()
	if e.sweep.callCount() != 1 || ids[0] != ids[1] || ids[0] == 0 {
		t.Fatalf("calls=%d ids=%v", e.sweep.callCount(), ids)
	}
}

func TestScanErrorKeepsHostState(t *testing.T) {
	e := newTestEnv(t)
	sub, _ := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "192.168.1.0/24"})
	e.sweep.results = []scanner.Result{{IP: netip.MustParseAddr("192.168.1.3"), RTT: time.Millisecond}}
	e.svc.ScanSubnet(ctx, sub.ID, "manual")
	e.sweep.err = errors.New("socket: operation not permitted")
	run, err := e.svc.ScanSubnet(ctx, sub.ID, "manual")
	wantErr[*StepError](t, err)
	if !strings.Contains(run.Error, "not permitted") {
		t.Fatalf("run error not recorded: %+v", run)
	}
	hosts, _ := e.st.ListHosts(ctx, sub.ID)
	if !hosts[0].Alive {
		t.Fatal("a failed scan must not mark hosts offline")
	}
}

func TestScanUnavailableAndTooLarge(t *testing.T) {
	e := newTestEnv(t)
	sub, _ := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "192.168.1.0/24"})
	noScan := New(Options{Store: e.st, Kea: e.kea, DNS: e.dns, ScannerError: "no NET_RAW capability"})
	_, err := noScan.ScanSubnet(ctx, sub.ID, "manual")
	if ue := wantErr[*UnavailableError](t, err); !strings.Contains(ue.Msg, "no NET_RAW") {
		t.Fatalf("message: %s", ue.Msg)
	}
	big, _ := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "10.0.0.0/21"})
	_, err = e.svc.ScanSubnet(ctx, big.ID, "manual")
	wantErr[*ValidationError](t, err)
	if _, err := e.svc.ScanSubnet(ctx, 999, "manual"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestSchedulerScansEnabledSubnetsOnly(t *testing.T) {
	e := newTestEnv(t)
	on, _ := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "192.168.1.0/24", ScanEnabled: true})
	off, _ := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "192.168.2.0/24"})
	cctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { e.svc.RunScheduler(cctx, time.Hour); close(done) }()
	waitFor(t, func() bool { run, _ := e.st.LastScanRun(ctx, on.ID); return run != nil && run.FinishedAt != nil })
	cancel()
	<-done
	run, _ := e.st.LastScanRun(ctx, on.ID)
	none, _ := e.st.LastScanRun(ctx, off.ID)
	if run.Trigger != "scheduled" || none != nil {
		t.Fatalf("on=%+v off=%+v", run, none)
	}
}

func TestScanTimeoutStillFinishesRun(t *testing.T) {
	e := newTestEnv(t)
	sub, _ := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "192.168.1.0/24"})
	e.sweep.err = context.DeadlineExceeded
	run, err := e.svc.ScanSubnet(ctx, sub.ID, "manual")
	wantErr[*StepError](t, err)
	if run.FinishedAt == nil || !strings.Contains(run.Error, "deadline exceeded") {
		t.Fatalf("returned run: %+v", run)
	}
	stored, _ := e.st.LastScanRun(ctx, sub.ID)
	if stored == nil || stored.FinishedAt == nil || stored.Error == "" {
		t.Fatalf("stored run left unfinished: %+v", stored)
	}
}
