# One Service, Two Runtimes

The same small HTTP service written twice, in Go and in C#, built three ways
(Go, .NET on the JIT, .NET Native AOT), run in identical containers and
measured on throughput, latency, memory, cold start, image size and build
time. The write-up is at <https://stepinto.dev/posts/dotnet-to-go-measured/>.

## The service

An in-memory orders API. Three routes, no database, no packages beyond the
standard library on the Go side and the shared framework on the .NET side.

| Route | Does |
|---|---|
| `GET /healthz` | `200 ok` |
| `POST /orders` | Validates `{customer, lines:[{sku, qty, unit_pence}]}`, totals it, stores it, `201` with the order |
| `GET /orders/{id}` | `200` with the order, or `404 {"error":"not found"}` |

The store keeps the most recent 10,000 orders and evicts the oldest, so a long
load run measures the runtime and not a growing heap.

- `go/main.go`: `net/http`, `encoding/json`, a mutex. Go 1.27, built static,
  shipped in a `scratch` image.
- `dotnet/Program.cs`: minimal API on `CreateSlimBuilder`, source-generated
  JSON. One file, two builds: `dotnet publish` on the JIT in the `aspnet:10.0`
  image, and `dotnet publish -p:PublishAot=true` in `runtime-deps:10.0`.

## Run it

You need Docker, Go (for the cold start probe, which runs on the host) and
Python 3.

```sh
./bench/bench.sh go           # one target
./bench/bench.sh all          # go, dotnet, dotnet-aot, then results/summary.csv
```

For each target the script does a clean `docker build --no-cache` and times
it, reads the image and artefact sizes, starts the container under a 2 CPU
and 512 MB limit, stops and starts it twenty times with `bench/coldstart`
timing the first healthy reply and the first real request, reads idle memory,
warms the service for ten seconds, runs k6 at 64 virtual users for thirty
seconds, and reads memory again. `VUS`, `DURATION` and `COLD` override the
defaults.

k6 runs in a container on the same compose network as the service, so the
host's port forwarding is not in the measured path. The cold start probe runs
on the host through the forwarded port, and reports the Docker CLI's own
`docker start` time separately so it can be ignored.

## What is measured

| Column | Meaning |
|---|---|
| `req_per_s` | Requests completed per second over the 30 s run |
| `p50_ms`, `p90_ms`, `p99_ms`, `max_ms` | Request time as k6 saw it |
| `failed` | Responses other than 200, 201 or the expected 404 |
| `idle_rss_mb` | Container memory a second after the cold starts, no load yet |
| `loaded_rss_mb` | Container memory at the end of the load run |
| `ready_ms` | `docker start` returning to the first `200` from `/healthz`, median of 20 |
| `first_order_ms` | The first `POST /orders` after that, median of 20 |
| `image_mb` | Compressed image, what a pull transfers |
| `image_unpacked_mb` | The image on disk |
| `artefact_mb` | The binary, or the publish directory for the JIT build |
| `build_s` | Clean build, base images already present |
| `lines` | Non-blank, non-comment lines in the one source file |

Memory is `docker stats`, which is the cgroup's usage for the container.

## Base image sizes, for the other row

Measured 30 October 2026 on arm64, compressed then unpacked. The bench uses
the Debian defaults; swapping in the chiseled tags changes only the image
size column.

| Base image | Compressed | Unpacked |
|---|---|---|
| `mcr.microsoft.com/dotnet/aspnet:10.0` | 89.4 MB | 370 MB |
| `mcr.microsoft.com/dotnet/aspnet:10.0-noble-chiseled` | 50.1 MB | 185 MB |
| `mcr.microsoft.com/dotnet/runtime-deps:10.0` | 43.9 MB | 203 MB |
| `mcr.microsoft.com/dotnet/runtime-deps:10.0-noble-chiseled` | 4.6 MB | 17.6 MB |
| `scratch` | 0 | 0 |

## Results

`results/summary.csv` is the run behind the post: 30 October 2026, Docker
Desktop on an Apple M4 Max (arm64 Linux VM, 16 vCPU, 8 GB), Go 1.27.3, .NET
SDK 10.0.403. The per-run load output and the cold start samples are beside
it.
