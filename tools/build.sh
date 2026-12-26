#!/usr/bin/env bash
# 사용법: tools/build.sh 버전 계정/저장소   결과는 dist/
set -euo pipefail
v=$1 repo=$2
rm -rf dist && mkdir dist
export GOOS=windows GOARCH=amd64 CGO_ENABLED=0
flags="-s -w -H windowsgui -X main.version=$v -X main.repo=$repo"
go build -trimpath -ldflags "$flags" -o dist/SoccerCast.exe .
go build -trimpath -ldflags "$flags -X main.testBuild=1" -o dist/SoccerCast-Dev.exe .
go build -trimpath -ldflags "$flags -X main.managerBuild=1" -o dist/SoccerCast-Manager.exe .
entry() { printf '"%s":{"name":"%s","size":%s,"sha256":"%s"}' "$1" "$2" "$(stat -c %s "dist/$2")" "$(sha256sum "dist/$2" | cut -d' ' -f1)"; }
printf '{"version":"%s","files":{%s,%s,%s}}\n' "$v" "$(entry main SoccerCast.exe)" "$(entry test SoccerCast-Dev.exe)" "$(entry manager SoccerCast-Manager.exe)" > dist/latest.json
cat dist/latest.json
