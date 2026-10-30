// coldstart starts a stopped container and times it from the host.
//
//	coldstart <container> <url> [runs]
//
// For each run: docker start, then poll GET <url>/healthz every millisecond
// until it answers 200, then one POST /orders and the time for that. Prints
// CSV: run, docker_start_ms, ready_ms, first_order_ms. ready_ms counts from
// the moment `docker start` returned, so the Docker CLI's own overhead is
// reported separately rather than mixed in.
package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func main() {
	name, base := os.Args[1], os.Args[2]
	runs := 20
	if len(os.Args) > 3 {
		runs, _ = strconv.Atoi(os.Args[3])
	}
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	fmt.Println("run,docker_start_ms,ready_ms,first_order_ms")
	for i := 1; i <= runs; i++ {
		exec.Command("docker", "stop", "-t", "1", name).Run()
		t0 := time.Now()
		if out, err := exec.Command("docker", "start", name).CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr, "docker start: %v %s\n", err, out)
			os.Exit(1)
		}
		t1 := time.Now()
		for {
			resp, err := client.Get(base + "/healthz")
			if err == nil {
				io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				if resp.StatusCode == 200 {
					break
				}
			}
			if time.Since(t1) > 30*time.Second {
				fmt.Fprintln(os.Stderr, "never became ready")
				os.Exit(1)
			}
			time.Sleep(time.Millisecond)
		}
		t2 := time.Now()
		body := `{"customer":"acme","lines":[{"sku":"A-100","qty":2,"unit_pence":1999}]}`
		resp, err := client.Post(base+"/orders", "application/json", strings.NewReader(body))
		if err != nil || resp.StatusCode != 201 {
			fmt.Fprintln(os.Stderr, "first order failed", err)
			os.Exit(1)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		t3 := time.Now()
		fmt.Printf("%d,%.1f,%.1f,%.1f\n", i,
			float64(t1.Sub(t0).Microseconds())/1000,
			float64(t2.Sub(t1).Microseconds())/1000,
			float64(t3.Sub(t2).Microseconds())/1000)
	}
}
