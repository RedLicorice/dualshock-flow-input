#!/usr/bin/env bash
# Builds Flow, installs it as a systemd user service (stopped: you start it), and optionally trains the model.
#   deploy/install.sh                 build + install
#   deploy/install.sh book.epub ...   also build the Italian model from these texts
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
bin_dir=${FLOW_BIN_DIR:-$HOME/.local/bin}
conf=${XDG_CONFIG_HOME:-$HOME/.config}
unit_dir=$conf/systemd/user

mkdir -p "$bin_dir" "$unit_dir" "$conf/flow"
cd "$here"
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$bin_dir/flow" ./cmd/flow
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$bin_dir/flowtrain" ./cmd/flowtrain
sed "s|@BIN@|$bin_dir/flow|" deploy/flow.service.in > "$unit_dir/flow.service"
[ -f "$conf/flow/flow.env" ] || cp deploy/flow.env.example "$conf/flow/flow.env"
systemctl --user daemon-reload
if [ "$#" -gt 0 ]; then "$bin_dir/flowtrain" "$@"; fi
echo "installed: $bin_dir/flow, $unit_dir/flow.service"
echo "start:   systemctl --user start flow      (stop: systemctl --user stop flow)"
echo "at login: systemctl --user enable flow"
