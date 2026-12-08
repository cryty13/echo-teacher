#!/bin/sh
# Copia as bibliotecas nativas que o binário precisa (sherpa-onnx, onnxruntime
# e piper-phonemize) dos módulos Go para uma pasta só.
#
#   sh scripts/bibliotecas-nativas.sh /out/lib
#
# Roda no build do Docker (Linux amd64 ou arm64). Na imagem final, essa pasta
# vira /opt/professor/lib e o LD_LIBRARY_PATH aponta para ela.
set -eu

destino="${1:?uso: bibliotecas-nativas.sh <pasta de destino>}"

case "$(go env GOARCH)" in
  amd64) tripla=x86_64-unknown-linux-gnu ;;
  arm64) tripla=aarch64-unknown-linux-gnu ;;
  arm)   tripla=arm-unknown-linux-gnueabihf ;;
  *) echo "arquitetura $(go env GOARCH) sem bibliotecas do sherpa-onnx" >&2; exit 1 ;;
esac

mkdir -p "$destino"
for modulo in github.com/k2-fsa/sherpa-onnx-go-linux/v2 github.com/csukuangfj/piper-phonemize-go-linux; do
  pasta="$(go list -m -f '{{.Dir}}' "$modulo")"
  if [ -z "$pasta" ] || [ ! -d "$pasta/lib/$tripla" ]; then
    echo "não achei as bibliotecas de $modulo para $tripla (rode 'go mod download')" >&2
    exit 1
  fi
  cp -a "$pasta/lib/$tripla/." "$destino/"
done
echo "bibliotecas nativas ($tripla):"
ls -1 "$destino"
