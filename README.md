# One Service, Two Runtimes

The same small HTTP service written twice, in Go and in C#, built three ways
(Go, .NET on the JIT, .NET Native AOT), run in identical containers and
measured on throughput, latency, memory, cold start, image size and build
time. The write-up is at
<https://stepinto.dev/go/one-service-two-runtimes-measured/>.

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

Docker alone is not enough. The host needs three things:

- Docker with Compose.
- Go 1.27 or later, to build the cold start probe, which runs on the host.
  An older Go from 1.21 on fetches the 1.27 toolchain by itself unless
  `GOTOOLCHAIN=local` is set.
- Python 3, for the size arithmetic and for `bench/summarise.py`.

```sh
./bench/bench.sh go           # one target
./bench/bench.sh all          # go, dotnet, dotnet-aot, then results/summary.csv
```

For each target the script does a clean `docker build --no-cache` and times
it, reads the image and artefact sizes, starts the container under a 2 CPU
and 512 MB limit, stops and starts it twenty times with `bench/coldstart`
timing the first healthy reply and the first real request, reads idle memory,
warms the service for ten seconds, runs the load generator at 64 connections
for thirty seconds three times while sampling the service's CPU every second,
and reads memory again. The middle run of the three by request rate is the
one reported.

| Variable | Default | Sets |
|---|---|---|
| `CONNS` | `64` | Connections the load generator holds open |
| `DURATION` | `30s` | Length of each load run |
| `REPS` | `3` | Load runs per target |
| `COLD` | `20` | Cold starts per target |

```sh
CONNS=128 REPS=5 ./bench/bench.sh go
```

The load generator is `bench/loadgen`, a small Go program. It runs in a
container on the same compose network as the service, so the host's port
forwarding is not in the measured path. Each connection loops over
`POST /orders`, `GET /orders/{id}` and a `GET` for an order that does not
exist. The cold start probe runs on the host through the forwarded port, and
reports the Docker CLI's own `docker start` time separately so it can be
ignored.

## What is measured

| Column | Meaning |
|---|---|
| `toolchain` | The compiler version, read from the image |
| `req_per_s` | Requests completed per second in the middle run of the three |
| `req_per_s_min`, `req_per_s_max` | The slowest and fastest of the three runs |
| `p50_ms`, `p90_ms`, `p99_ms`, `max_ms` | Request time as the load generator saw it, same run as `req_per_s` |
| `failed` | Responses other than 200, 201 or the expected 404 |
| `cpu_pct_p90` | 90th percentile of the service's CPU, sampled each second across the load runs. Near 200 means the service was saturated and not the load generator |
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
