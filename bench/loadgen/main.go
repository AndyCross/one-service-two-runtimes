// loadgen drives the orders service from inside the compose network.
//
//	loadgen -target http://go:8080 -conns 64 -duration 30s
//
// Each connection loops: POST /orders, GET /orders/{id}, GET /orders/nope.
// Every request's wall time is kept, and the summary is printed as JSON:
// requests per second, median, p90, p99 and max in milliseconds, and the
// count of responses that were not 200, 201 or the expected 404.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"sync"
	"time"
)

const body = `{"customer":"acme","lines":[{"sku":"A-100","qty":2,"unit_pence":1999},{"sku":"B-220","qty":1,"unit_pence":4550},{"sku":"C-003","qty":10,"unit_pence":99}]}`

type result struct {
	lat    []time.Duration
	failed int
}

func main() {
	target := flag.String("target", "http://go:8080", "base URL")
	conns := flag.Int("conns", 64, "concurrent connections")
	dur := flag.Duration("duration", 30*time.Second, "run length")
	flag.Parse()

	tr := &http.Transport{MaxIdleConns: *conns * 2, MaxIdleConnsPerHost: *conns * 2, DisableCompression: true}
	client := &http.Client{Transport: tr, Timeout: 10 * time.Second}

	var wg sync.WaitGroup
	results := make([]result, *conns)
	deadline := time.Now().Add(*dur)
	start := time.Now()
	for i := range *conns {
		wg.Add(1)
		go func(r *result) {
			defer wg.Done()
			r.lat = make([]time.Duration, 0, 1<<16)
			var created struct {
				ID         string `json:"id"`
				TotalPence int    `json:"total_pence"`
			}
			for time.Now().Before(deadline) {
				// 1. create
				t := time.Now()
				resp, err := client.Post(*target+"/orders", "application/json", bytes.NewReader([]byte(body)))
				if err != nil {
					r.failed++
					r.lat = append(r.lat, time.Since(t))
					continue
				}
				b, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				r.lat = append(r.lat, time.Since(t))
				if resp.StatusCode != 201 || json.Unmarshal(b, &created) != nil || created.TotalPence != 9538 {
					r.failed++
					continue
				}
				// 2. read it back
				t = time.Now()
				resp, err = client.Get(*target + "/orders/" + created.ID)
				if err != nil {
					r.failed++
					r.lat = append(r.lat, time.Since(t))
					continue
				}
				b, _ = io.ReadAll(resp.Body)
				resp.Body.Close()
				r.lat = append(r.lat, time.Since(t))
				if resp.StatusCode != 200 || !bytes.Contains(b, []byte(`"total_pence":9538`)) {
					r.failed++
				}
				// 3. one that does not exist
				t = time.Now()
				resp, err = client.Get(*target + "/orders/nope")
				if err != nil {
					r.failed++
					r.lat = append(r.lat, time.Since(t))
					continue
				}
				io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				r.lat = append(r.lat, time.Since(t))
				if resp.StatusCode != 404 {
					r.failed++
				}
			}
		}(&results[i])
	}
	wg.Wait()
	elapsed := time.Since(start)

	var all []time.Duration
	failed := 0
	for _, r := range results {
		all = append(all, r.lat...)
		failed += r.failed
	}
	sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })
	pct := func(p float64) float64 {
		if len(all) == 0 {
			return 0
		}
		i := int(p * float64(len(all)-1))
		return float64(all[i].Microseconds()) / 1000
	}
	out := map[string]any{
		"count":   len(all),
		"seconds": elapsed.Seconds(),
		"rate":    float64(len(all)) / elapsed.Seconds(),
		"med":     pct(0.5),
		"p90":     pct(0.9),
		"p99":     pct(0.99),
		"max":     pct(1),
		"failed":  failed,
		"conns":   *conns,
	}
	json.NewEncoder(os.Stdout).Encode(out)
	if failed > 0 {
		fmt.Fprintf(os.Stderr, "%d failed\n", failed)
	}
}
