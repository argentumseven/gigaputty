#!/bin/sh
# Installed copies share the program, never the profile. The portable archive
# launches the binary directly and keeps its profile beside the executable.
set -eu
export GIGAPUTTY_HOME="${GIGAPUTTY_HOME:-${XDG_CONFIG_HOME:-$HOME/.config}/gigaputty}"
exec "${0%/*}/../lib/gigaputty/gigaputty" "$@"
