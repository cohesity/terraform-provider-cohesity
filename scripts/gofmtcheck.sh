#!/usr/bin/env bash

# Check gofmt
echo "==> Checking that code complies with gofmt requirements..."
# ./cohesity is the frozen SDKv2 implementation and is intentionally not reformatted.
gofmt_files=$(gofmt -l `find . -name '*.go' -not -path './cohesity/*' -not -path './vendor/*'`)
if [[ -n ${gofmt_files} ]]; then
    echo 'gofmt needs running on the following files:'
    echo "${gofmt_files}"
    echo "You can use the command: \`make fmt\` to reformat code."
    exit 1
fi

exit 0
