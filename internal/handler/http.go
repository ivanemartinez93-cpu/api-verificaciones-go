package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/ivanemartinez93-cpu/api-verificaciones-go/internal/model"
	"github.com/ivanemartinez93-cpu/api-verificaciones-go/internal/repository"
)

const maxBatch = 32

var validID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
var validSHA = regexp.MustCompile(`^[a-f0-9]{64}$`)

type Store interface {
	Create(context.Context, model.Verification) (model.Verification, error)
	Get(context.Context, string) (model.Verification, error)
	Update(context.Context, model.Verification) (model.Verification, error)
	Delete(context.Context, string) error
}

type API struct {
	store   Store
	timeout time.Duration
	limit   int
}

type result struct {
	ID     string              `json:"id"`
	Status string              `json:"status"`
	Data   *model.Verification `json:"data,omitempty"`
}

func Routes(store Store, timeout time.Duration, limit int) http.Handler {
	api := &API{store: store, timeout: timeout, limit: limit}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		write(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /verifications", api.create)
	mux.HandleFunc("GET /verifications/{id}", api.get)
	mux.HandleFunc("PUT /verifications/{id}", api.update)
	mux.HandleFunc("DELETE /verifications/{id}", api.remove)
	mux.HandleFunc("POST /batch", api.batch)
	return requestLog(mux)
}

func (a *API) create(w http.ResponseWriter, r *http.Request) {
	var item model.Verification
	if err := decode(w, r, &item); err != nil {
		fail(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if !validRecord(&item) {
		fail(w, http.StatusBadRequest, "invalid verification")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), a.timeout)
	defer cancel()
	saved, err := a.store.Create(ctx, item)
	switch {
	case err == nil:
		w.Header().Set("Location", "/verifications/"+saved.ID)
		write(w, http.StatusCreated, saved)
	case errors.Is(err, repository.ErrDuplicate):
		fail(w, http.StatusConflict, "ID already registered")
	case errors.Is(err, context.DeadlineExceeded):
		fail(w, http.StatusGatewayTimeout, "write timed out")
	default:
		slog.Error("create verification", "type", http.StatusInternalServerError)
		fail(w, http.StatusInternalServerError, "write failed")
	}
}

func (a *API) get(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validID.MatchString(id) {
		fail(w, http.StatusBadRequest, "invalid ID")
		return
	}
	item := a.lookup(r.Context(), id)
	codes := map[string]int{"found": 200, "missing": 404, "timeout": 504, "unavailable": 503}
	write(w, codes[item.Status], item)
}

func (a *API) batch(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := decode(w, r, &body); err != nil || len(body.IDs) < 1 || len(body.IDs) > maxBatch {
		fail(w, http.StatusBadRequest, "expected 1 to 32 IDs")
		return
	}
	for _, id := range body.IDs {
		if !validID.MatchString(id) {
			fail(w, http.StatusBadRequest, "invalid ID")
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	jobs := make(chan int, len(body.IDs))
	for pos := range body.IDs {
		jobs <- pos
	}
	close(jobs)
	results := make([]result, len(body.IDs))
	var workers sync.WaitGroup
	for range min(a.limit, len(body.IDs)) {
		workers.Go(func() {
			for pos := range jobs {
				results[pos] = a.lookup(ctx, body.IDs[pos])
			}
		})
	}
	workers.Wait()
	write(w, http.StatusOK, map[string][]result{"results": results})
}

func (a *API) lookup(parent context.Context, id string) result {
	ctx, cancel := context.WithTimeout(parent, a.timeout)
	defer cancel()
	item, err := a.store.Get(ctx, id)
	switch {
	case err == nil:
		return result{ID: id, Status: "found", Data: &item}
	case errors.Is(err, repository.ErrMissing):
		return result{ID: id, Status: "missing"}
	case errors.Is(err, context.DeadlineExceeded):
		return result{ID: id, Status: "timeout"}
	default:
		return result{ID: id, Status: "unavailable"}
	}
}

func decode(w http.ResponseWriter, r *http.Request, target any) error {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("trailing JSON data")
	}
	return nil
}

func fail(w http.ResponseWriter, code int, message string) {
	write(w, code, map[string]string{"error": message})
}

func write(w http.ResponseWriter, code int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		slog.Warn("write JSON response", "reason", "connection or serialization error")
	}
}

func validRecord(item *model.Verification) bool {
	item.Source = strings.TrimSpace(item.Source)
	return validID.MatchString(item.ID) && item.Source != "" && len(item.Source) <= 120 &&
		validSHA.MatchString(item.SHA256) && (item.Status == "confirmed" || item.Status == "failed") &&
		item.CreatedAt.IsZero()
}

func (a *API) update(w http.ResponseWriter, r *http.Request) {
	var item model.Verification
	if err := decode(w, r, &item); err != nil {
		fail(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	id := r.PathValue("id")
	if item.ID != "" && item.ID != id {
		fail(w, http.StatusBadRequest, "body and URL IDs differ")
		return
	}
	item.ID = id
	if !validRecord(&item) {
		fail(w, http.StatusBadRequest, "invalid verification")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), a.timeout)
	defer cancel()
	saved, err := a.store.Update(ctx, item)
	if err != nil {
		mutationError(w, err)
		return
	}
	write(w, http.StatusOK, saved)
}

func (a *API) remove(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validID.MatchString(id) {
		fail(w, http.StatusBadRequest, "invalid ID")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), a.timeout)
	defer cancel()
	if err := a.store.Delete(ctx, id); err != nil {
		mutationError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func mutationError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, repository.ErrMissing):
		fail(w, http.StatusNotFound, "verification not found")
	case errors.Is(err, context.DeadlineExceeded):
		fail(w, http.StatusGatewayTimeout, "write timed out")
	default:
		fail(w, http.StatusInternalServerError, "write failed")
	}
}

type responseStatus struct {
	http.ResponseWriter
	status int
}

func (w *responseStatus) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
		w.ResponseWriter.WriteHeader(code)
	}
}

func (w *responseStatus) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(data)
}

func requestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		recorder := &responseStatus{ResponseWriter: w}
		defer func() {
			if recover() != nil {
				if recorder.status != 0 {
					panic(http.ErrAbortHandler)
				}
				fail(recorder, http.StatusInternalServerError, "internal error")
			}
			slog.Info("request completed", "method", r.Method, "status", recorder.status,
				"duration_ms", time.Since(started).Milliseconds())
		}()
		next.ServeHTTP(recorder, r)
	})
}
