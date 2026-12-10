#!/usr/bin/env bash
set -uo pipefail
export PATH=$HOME/go/bin:$PATH
export GOPATH=$HOME/.gopath
export GOPROXY=https://goproxy.cn,direct
cd /mnt/e/sd/sub2api/backend || exit 1
echo "== go vet/build =="
go build ./internal/handler/... ./internal/service/... 2>&1 | head -60
echo "BUILD_EXIT=${PIPESTATUS[0]}"
echo "== unit tests: handler (anthropic validation + no_account + error normalize) =="
go test -tags unit -count=1 -run 'TestValidateAnthropicRequest|TestValidateThinkingSignatures|TestClassify|TestNormalizeClaudeErrorType|TestStandardizeAnthropicNotFound' ./internal/handler/ 2>&1 | tail -30
echo "TEST_HANDLER_EXIT=${PIPESTATUS[0]}"
echo "== unit tests: service (claude error normalize + signature registry) =="
go test -tags unit -count=1 -run 'TestNormalizeClaudeErrorType|TestSignaturePairFingerprint|TestSignatureRegistry_|TestHarvestSignaturesFromBody|TestStreamThinkingAccumulator|TestRegisterHarvestedSignatures' ./internal/service/ 2>&1 | tail -30
echo "TEST_SERVICE_EXIT=${PIPESTATUS[0]}"
