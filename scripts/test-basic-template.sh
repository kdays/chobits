#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
work_dir="$(mktemp -d)"
trap 'rm -rf "${work_dir}"' EXIT
export GOCACHE="${GOCACHE:-${work_dir}/go-build-cache}"

app_dir="${work_dir}/basic"
cp -R "${repo_root}/template/basic/." "${app_dir}/"

while IFS= read -r -d '' file; do
  target="${file%.tmpl}"
  sed \
    -e 's#{{MODULE}}#example.com/chobits-basic#g' \
    -e 's#{{APP_NAME}}#chobits-basic#g' \
    "${file}" > "${target}"
  rm "${file}"
done < <(find "${app_dir}" -type f -name '*.tmpl' -print0)

cat >> "${app_dir}/go.mod" <<EOF

replace github.com/kdays/chobits => ${repo_root}
EOF

(
  cd "${app_dir}"
  go mod tidy
  go test ./...
  go run ./cmd/server version >/dev/null
)
