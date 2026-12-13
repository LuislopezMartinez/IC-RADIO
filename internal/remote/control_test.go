package remote

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
)

func TestRemoteCIVFreshnessUsesServerTime(t *testing.T) {
	received := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	serverTime := received.Add(-45 * time.Second)
	for _, tt := range []struct {
		name                 string
		sampledAt, lastReply time.Time
		date                 string
		want                 time.Time
	}{
		{"fresh despite clock skew", serverTime, serverTime.Add(-100 * time.Millisecond), "", received.Add(-100 * time.Millisecond)},
		{"stale despite clock skew", serverTime, serverTime.Add(-3 * time.Second), "", received.Add(-3 * time.Second)},
		{"no CI-V traffic yet", serverTime, time.Time{}, "", time.Time{}},
		{"older server", time.Time{}, serverTime.Add(-500 * time.Millisecond), serverTime.Format(http.TimeFormat), received.Add(-time.Second)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := display{State: civ.State{LastReply: tt.lastReply}, SampledAt: tt.sampledAt}
			var clock snapshotClock
			clock.localize(&d, received, tt.date)
			if !d.State.LastReply.Equal(tt.want) {
				t.Fatalf("LastReply = %v, want %v", d.State.LastReply, tt.want)
			}
		})
	}
}

func TestPendingTuneCommandsCoalesceWithoutCrossingOtherActions(t *testing.T) {
	c := &Client{ctx: context.Background(), commandReady: make(chan struct{}, 1)}
	for _, cmd := range []request{
		{Action: "tune", Value: 7100000},
		{Action: "tune", Value: 7101000},
		{Action: "mode", Value: 1},
		{Action: "tune", Value: 14100000},
	} {
		if !c.send(cmd) {
			t.Fatal("command rejected")
		}
	}
	if len(c.commands) != 3 || c.commands[0].Value != 7101000 ||
		c.commands[1].Action != "mode" || c.commands[2].Value != 14100000 {
		t.Fatalf("unexpected command sequence: %+v", c.commands)
	}
}

func TestRemoteSweepTimestampStaysStableAcrossPolls(t *testing.T) {
	received := time.Now()
	serverTime := received.Add(-time.Minute)
	at := serverTime.Add(-100 * time.Millisecond)
	wire := display{SampledAt: serverTime, State: civ.State{
		Sweep: civ.Sweep{At: at}, TXSweep: civ.Sweep{At: at}, FrequencyAt: at,
		IF: civ.FilterState{ModeAt: at},
	}}
	first, next := wire, wire
	next.SampledAt = serverTime.Add(40 * time.Millisecond)
	var clock snapshotClock
	clock.localize(&first, received, "")
	clock.localize(&next, received.Add(56*time.Millisecond), "")
	want := received.Add(-100 * time.Millisecond)
	for _, got := range []time.Time{first.State.Sweep.At, next.State.Sweep.At,
		next.State.TXSweep.At, next.State.FrequencyAt, next.State.IF.ModeAt} {
		if !got.Equal(want) {
			t.Fatalf("localized timestamp = %v, want %v", got, want)
		}
	}
}

func TestRemoteDisplaySurvivesBriefHTTPFailure(t *testing.T) {
	var status atomic.Int32
	status.Store(http.StatusOK)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if code := int(status.Load()); code != http.StatusOK {
			w.WriteHeader(code)
			return
		}
		now := time.Now()
		_ = json.NewEncoder(w).Encode(display{SampledAt: now, State: civ.State{
			LastReply: now, Sweep: civ.Sweep{At: now, Low: 14000000, High: 14200000},
		}})
	}))
	defer server.Close()
	client := &Client{ctx: context.Background(), endpoint: server.URL, http: server.Client()}
	if !client.refresh() {
		t.Fatal("initial refresh failed")
	}
	before := client.Snapshot()
	status.Store(http.StatusServiceUnavailable)
	if client.refresh() || client.Snapshot() != before {
		t.Fatal("brief HTTP failure cleared or changed the display")
	}
	client.lastSnapshot = time.Now().Add(-3 * time.Second)
	if client.refresh() || client.Snapshot().Error == "" {
		t.Fatal("prolonged failure must report loss of connection")
	}
}

func TestLocalNetworkControl(t *testing.T) {
	handler := Handler(&testRadio{}, func(password string) bool {
		return password == "test-password"
	}, func() {}, nil, nil, nil)
	for _, tt := range []struct {
		peer, password, origin string
		status                 int
	}{
		{"192.168.1.42:50000", "test-password", "", http.StatusOK},
		{"192.168.1.42:50000", "wrong", "", http.StatusUnauthorized},
		{"192.168.1.42:50000", "test-password", "https://example.com", http.StatusForbidden},
		{"203.0.113.42:50000", "test-password", "", http.StatusForbidden},
	} {
		req := httptest.NewRequest(http.MethodGet, "http://192.168.1.10:7300"+Path, nil)
		req.RemoteAddr = tt.peer
		req.SetBasicAuth("ic-radio", tt.password)
		req.Header.Set("Origin", tt.origin)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != tt.status {
			t.Errorf("peer %s: got status %d, want %d", tt.peer, res.Code, tt.status)
		}
	}
}

type testRadio struct {
	Radio
	wake chan struct{}
	tune chan int64
}

func (r *testRadio) EnsureRadioOn() bool {
	r.wake <- struct{}{}
	return true
}

func (r *testRadio) Tune(hz int64) bool {
	r.tune <- hz
	return true
}

func (r *testRadio) TakeDisplaySnapshot() (civ.State, [civ.Samples]byte) {
	state := civ.State{Frequency: 14200000, ModeKnown: true, LastReply: time.Now()}
	state.Sweep = civ.Sweep{Low: 14150000, High: 14250000}
	return state, [civ.Samples]byte{37}
}

func TestLoopbackControl(t *testing.T) {
	radio := &testRadio{wake: make(chan struct{}, 1), tune: make(chan int64, 1)}
	activity := make(chan struct{}, 1)
	server := httptest.NewServer(Handler(radio, func(password string) bool {
		return password == "test-password"
	}, func() {
		select {
		case activity <- struct{}{}:
		default:
		}
	}, nil, nil, nil))
	defer server.Close()
	endpoint := strings.TrimPrefix(server.URL, "http://")
	rejected := Connect(endpoint, "wrong-password")
	if !rejected.EnsureRadioOn() {
		t.Fatal("could not queue command")
	}
	deadline := time.Now().Add(time.Second)
	for rejected.Snapshot().Error != PasswordError && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	rejected.Close()
	if rejected.Snapshot().Error != PasswordError || len(radio.wake) != 0 || len(activity) != 0 {
		t.Fatal("invalid password was not rejected before the radio command and activity tracking")
	}
	client := Connect(endpoint, "test-password")
	defer client.Close()

	if !client.EnsureRadioOn() || !client.Tune(14201000) {
		t.Fatal("could not queue control commands")
	}
	select {
	case <-radio.wake:
	case <-time.After(time.Second):
		t.Fatal("wake did not reach the radio")
	}
	select {
	case got := <-radio.tune:
		if got != 14201000 {
			t.Fatalf("radio received frequency %d", got)
		}
	case <-time.After(time.Second):
		t.Fatal("tune did not reach the radio")
	}
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		state, peaks := client.TakeDisplaySnapshot()
		if state.ModeKnown && state.Frequency == 14200000 && state.Sweep.High == 14250000 && peaks[0] == 37 {
			if len(activity) == 0 {
				t.Fatal("authenticated requests did not report client activity")
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("client did not receive the radio state and scope data")
}
