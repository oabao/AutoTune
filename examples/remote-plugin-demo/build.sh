#!/bin/sh
# 打包 Demo 外部插件为 tar.gz（manifest.json + entrypoint + 资源），并打印 SHA256。
set -e
cd "$(dirname "$0")"

chmod +x plugin.py bin/plugin
OUT="remote-plugin-demo.tar.gz"
tar -czf "$OUT" manifest.json plugin.py bin/plugin

if command -v shasum >/dev/null 2>&1; then
  SHA=$(shasum -a 256 "$OUT" | awk '{print $1}')
else
  SHA=$(sha256sum "$OUT" | awk '{print $1}')
fi

echo "artifact: $(pwd)/$OUT"
echo "sha256:   $SHA"
