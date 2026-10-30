// The orders service, Go edition. Standard library only.
//
//	GET  /healthz          -> 200 "ok"
//	POST /orders           -> 201 {order}   or 400 {"error": ...}
//	GET  /orders/{id}      -> 200 {order}   or 404 {"error": "not found"}
//
// The store is an in-memory map capped at 10,000 orders, oldest evicted, so a
// long load run measures the runtime and not an ever-growing heap.
package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"sync"
	"time"
)

const maxOrders = 10_000

type Line struct {
	SKU       string `json:"sku"`
	Qty       int    `json:"qty"`
	UnitPence int    `json:"unit_pence"`
}

type NewOrder struct {
	Customer string `json:"customer"`
	Lines    []Line `json:"lines"`
}

type Order struct {
	ID         string    `json:"id"`
	Customer   string    `json:"customer"`
	Lines      []Line    `json:"lines"`
	TotalPence int       `json:"total_pence"`
	CreatedAt  time.Time `json:"created_at"`
}

type Store struct {
	mu     sync.Mutex
	orders map[string]*Order
	ring   [maxOrders]string
	next   int
}

func NewStore() *Store { return &Store{orders: make(map[string]*Order, maxOrders)} }

func (s *Store) Put(o *Order) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if old := s.ring[s.next]; old != "" {
		delete(s.orders, old)
	}
	s.ring[s.next] = o.ID
	s.next = (s.next + 1) % maxOrders
	s.orders[o.ID] = o
}

func (s *Store) Get(id string) (*Order, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.orders[id]
	return o, ok
}

func validate(n *NewOrder) error {
	if n.Customer == "" {
		return errors.New("customer is required")
	}
	if len(n.Lines) == 0 || len(n.Lines) > 100 {
		return errors.New("between 1 and 100 lines")
	}
	for _, l := range n.Lines {
		if l.SKU == "" || l.Qty <= 0 || l.UnitPence < 0 {
			return errors.New("each line needs a sku, a positive qty and a non-negative unit_pence")
		}
	}
	return nil
}

func newID() string {
	var b [8]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func main() {
	store := NewStore()
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Write([]byte("ok"))
	})

	mux.HandleFunc("POST /orders", func(w http.ResponseWriter, r *http.Request) {
		var n NewOrder
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&n); err != nil {
			writeError(w, http.StatusBadRequest, "invalid json")
			return
		}
		if err := validate(&n); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		o := &Order{ID: newID(), Customer: n.Customer, Lines: n.Lines, CreatedAt: time.Now().UTC()}
		for _, l := range n.Lines {
			o.TotalPence += l.Qty * l.UnitPence
		}
		store.Put(o)
		writeJSON(w, http.StatusCreated, o)
	})

	mux.HandleFunc("GET /orders/{id}", func(w http.ResponseWriter, r *http.Request) {
		o, ok := store.Get(r.PathValue("id"))
		if !ok {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		writeJSON(w, http.StatusOK, o)
	})

	addr := ":8080"
	if p := os.Getenv("PORT"); p != "" {
		addr = ":" + p
	}
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(srv.ListenAndServe())
}
