#!/usr/bin/env bash
# ./bench/bench.sh <go|dotnet|dotnet-aot>   build, size, cold start, load, memory
# ./bench/bench.sh all                      every target, then results/summary.csv
set -euo pipefail
exec </dev/null   # nothing here reads stdin, and docker compose run must not grab it
cd "$(dirname "$0")/.."
CONNS=${CONNS:-64}; DURATION=${DURATION:-30s}; COLD=${COLD:-20}; REPS=${REPS:-3}
# Per target: published port, the artefact inside the image, the source file.
port()     { case $1 in go) echo 18081;; dotnet) echo 18082;; dotnet-aot) echo 18083;; esac; }
artefact() { case $1 in go) echo /service;; dotnet) echo /app;; dotnet-aot) echo /app/service;; esac; }
src()      { case $1 in go) echo go/main.go;; *) echo dotnet/Program.cs;; esac; }

mem_mb() { docker stats --no-stream --format '{{.MemUsage}}' "$1" | awk '{v=$1; if (v ~ /GiB/) {sub(/GiB/,"",v); v*=1024} else if (v ~ /KiB/) {sub(/KiB/,"",v); v/=1024} else sub(/MiB/,"",v); printf "%.1f", v}'; }

measure() {
  local t=$1 port; port=$(port "$1")
  echo "== $t: clean build"
  docker compose rm -sf "$t" >/dev/null 2>&1 || true
  local b0 b1; b0=$(date +%s.%N)
  docker compose build --no-cache "$t" >/dev/null 2>&1
  b1=$(date +%s.%N)
  local build_s; build_s=$(awk "BEGIN{printf \"%.0f\", $b1-$b0}")
  local image_b artefact_b
  image_b=$(docker image inspect "osr-$t" --format '{{.Size}}')
  local cid; cid=$(docker create "osr-$t")
  artefact_b=$(docker cp "$cid:$(artefact "$t")" - | wc -c | tr -d ' ')
  docker rm "$cid" >/dev/null
  echo "== $t: cold start x$COLD"
  docker compose up -d --no-build "$t" >/dev/null 2>&1
  local cname; cname=$(docker compose ps -q "$t")
  sleep 2
  ./bin/coldstart "$cname" "http://localhost:$port" "$COLD" > "results/$t-coldstart.csv"
  sleep 1
  local idle; idle=$(mem_mb "$cname")
  echo "== $t: warm up 10s, then load ${CONNS} connections for ${DURATION}, ${REPS} times"
  TARGET=$t CONNS=$CONNS DURATION=10s docker compose run -T --rm load >/dev/null 2>&1
  # Sample the service's CPU during the runs, so the row can show whether the
  # service (and not the load generator) was the thing being saturated.
  : > "results/$t-cpu.txt"
  ( while :; do docker stats --no-stream --format '{{.CPUPerc}}' "$cname" | tr -d '%' >> "results/$t-cpu.txt"; sleep 1; done ) &
  local sampler=$!
  for i in $(seq "$REPS"); do
    TARGET=$t CONNS=$CONNS DURATION=$DURATION docker compose run -T --rm load > "results/$t-load-$i.json"
    cat "results/$t-load-$i.json"
  done
  kill "$sampler" 2>/dev/null; wait "$sampler" 2>/dev/null || true
  local loaded; loaded=$(mem_mb "$cname")
  docker compose stop "$t" >/dev/null 2>&1
  {
    echo "toolchain=$(docker run --rm --entrypoint cat "osr-$t" /toolchain.txt 2>/dev/null || docker run --rm -v "$PWD/bin/cat-tc:/cat:ro" --entrypoint /cat "osr-$t")"
    echo "build_s=$build_s"
    echo "image_mb=$(python3 -c "print(f'{$image_b/1048576:.1f}')")"
    echo "image_unpacked_mb=$(docker image ls "osr-$t" --format '{{.Size}}' | awk '{v=$1; if (v ~ /GB/) {sub(/GB/,"",v); v*=1000} else sub(/MB/,"",v); printf "%.0f", v}')"
    echo "artefact_mb=$(python3 -c "print(f'{$artefact_b/1048576:.1f}')")"
    echo "idle_mb=$idle"
    echo "loaded_mb=$loaded"
    echo "cpu_pct=$(sort -n "results/$t-cpu.txt" | awk '{a[NR]=$1} END{print a[int(NR*0.9)+1]}')"
    echo "lines=$(grep -cve '^\s*$' -e '^\s*//' "$(src "$t")")"
  } > "results/$t-meta.txt"
  cat "results/$t-meta.txt"
}

mkdir -p bin results
docker compose build load >/dev/null 2>&1
(cd bench/coldstart && go build -o ../../bin/coldstart .)
# A static cat for scratch images, which have none.
[ -x bin/cat-tc ] || (cd bench/coldstart && cat > /tmp/cat-tc.go <<'G'
package main
import ("io";"os")
func main(){ f,_:=os.Open("/toolchain.txt"); io.Copy(os.Stdout,f) }
G
GOOS=linux GOARCH=$(docker version --format '{{.Server.Arch}}') CGO_ENABLED=0 go build -o ../../bin/cat-tc /tmp/cat-tc.go)

if [[ ${1:-} == all ]]; then
  for t in go dotnet dotnet-aot; do measure "$t"; done
  python3 bench/summarise.py
else
  measure "$1"
fi
