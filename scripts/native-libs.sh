#!/bin/sh
# Copies the native libraries the binary needs (sherpa-onnx, onnxruntime
# and piper-phonemize) from the Go modules into a single folder.
#
#   sh scripts/native-libs.sh /out/lib
#
# Runs in the Docker build (Linux amd64 or arm64). In the final image, that folder
# becomes /opt/professor/lib and LD_LIBRARY_PATH points to it.
set -eu

dest="${1:?usage: native-libs.sh <destination folder>}"

case "$(go env GOARCH)" in
  amd64) triple=x86_64-unknown-linux-gnu ;;
  arm64) triple=aarch64-unknown-linux-gnu ;;
  arm)   triple=arm-unknown-linux-gnueabihf ;;
  *) echo "architecture $(go env GOARCH) has no sherpa-onnx libraries" >&2; exit 1 ;;
esac

mkdir -p "$dest"
for module in github.com/k2-fsa/sherpa-onnx-go-linux/v2 github.com/csukuangfj/piper-phonemize-go-linux; do
  dir="$(go list -m -f '{{.Dir}}' "$module")"
  if [ -z "$dir" ] || [ ! -d "$dir/lib/$triple" ]; then
    echo "libraries of $module for $triple not found (run 'go mod download')" >&2
    exit 1
  fi
  cp -a "$dir/lib/$triple/." "$dest/"
done
echo "native libraries ($triple):"
ls -1 "$dest"
