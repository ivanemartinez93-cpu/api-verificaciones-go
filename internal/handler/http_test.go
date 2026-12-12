package handler

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ivanemartinez93-cpu/api-verificaciones-go/internal/model"
	"github.com/ivanemartinez93-cpu/api-verificaciones-go/internal/repository"
)

type stagedStore struct {
	Store
	active atomic.Int32
	peak   atomic.Int32
}

func (s *stagedStore) Get(ctx context.Context, id string) (model.Verification, error) {
	active := s.active.Add(1)
	defer s.active.Add(-1)
	for high := s.peak.Load(); active > high && !s.peak.CompareAndSwap(high, active); high = s.peak.Load() {
	}
	if id == "slow" {
		<-ctx.Done()
		return model.Verification{}, ctx.Err()
	}
	timer := time.NewTimer(time.Millisecond * 15)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return model.Verification{}, ctx.Err()
	case <-timer.C:
		if id == "missing" {
			return model.Verification{}, repository.ErrMissing
		}
		return model.Verification{ID: id}, nil
	}
}

func TestBatchKeepsPartialResultsAndOrder(t *testing.T) {
	store := &stagedStore{}
	handler := Routes(store, 100*time.Millisecond, 2)
	request := httptest.NewRequest("POST", "/batch", strings.NewReader(
		`{"ids":["slow","alpha","missing","omega"]}`,
	))
	reply := httptest.NewRecorder()
	handler.ServeHTTP(reply, request)
	var payload struct{ Results []result }
	if err := json.Unmarshal(reply.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	expected := []string{"timeout", "found", "missing", "found"}
	ids := []string{"slow", "alpha", "missing", "omega"}
	if reply.Code != 200 || len(payload.Results) != len(expected) {
		t.Fatalf("unexpected status or results: %d %v", reply.Code, payload.Results)
	}
	for i, item := range payload.Results {
		if item.ID != ids[i] || item.Status != expected[i] {
			t.Fatalf("item %d: %#v", i, item)
		}
	}
	if store.peak.Load() != 2 || store.active.Load() != 0 {
		t.Fatalf("invalid worker count or unfinished jobs: %d %d", store.peak.Load(), store.active.Load())
	}
}

func TestBatchStopsUsingCancelledContext(t *testing.T) {
	store := &stagedStore{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest("GET", "/verifications/slow", nil).WithContext(ctx)
	reply := httptest.NewRecorder()
	Routes(store, time.Second, 2).ServeHTTP(reply, req)
	if store.active.Load() != 0 || reply.Code != 503 {
		t.Fatalf("request did not unwind: active=%d response=%d", store.active.Load(), reply.Code)
	}
}

func BenchmarkBatch(b *testing.B) {
	for _, tc := range []struct {
		name    string
		workers int
	}{{"serial", 1}, {"cuatro", 4}} {
		b.Run(tc.name, func(b *testing.B) {
			h := Routes(&stagedStore{}, time.Second, tc.workers)
			for b.Loop() {
				request := httptest.NewRequest("POST", "/batch", strings.NewReader(
					`{"ids":["alpha","beta","gamma","delta","epsilon","zeta","eta","theta"]}`,
				))
				r := httptest.NewRecorder()
				h.ServeHTTP(r, request)
				if r.Code != 200 {
					b.Fatal(r.Code)
				}
			}
		})
	}
}
