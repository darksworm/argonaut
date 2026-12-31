#!/usr/bin/env bash
set -euo pipefail

tapes=$(cd "$(dirname "$0")/../assets/tapes" && pwd)
source "$tapes/versions.env"
github=https://github.com

install_picture_tools() {
  mkdir -p "$tools/bin" "$fonts"
  install_recorder
  install_cluster_tools
  install_fonts
  install_pillow
}

install_recorder() {
  download "$github/charmbracelet/vhs/releases/download/v$VHS_VERSION/vhs_${VHS_VERSION}_Linux_x86_64.tar.gz" "$VHS_SHA256" vhs.tar.gz
  unpack_program vhs.tar.gz vhs
  download "$github/eugeneware/ffmpeg-static/releases/download/$FFMPEG_STATIC_RELEASE/ffmpeg-linux-x64.gz" "$FFMPEG_SHA256" ffmpeg.gz
  gunzip -c "$tools/ffmpeg.gz" > "$tools/bin/ffmpeg"
  download "$github/dandavison/delta/releases/download/$DELTA_VERSION/delta-$DELTA_VERSION-x86_64-unknown-linux-gnu.tar.gz" "$DELTA_SHA256" delta.tar.gz
  unpack_program delta.tar.gz delta
}

install_cluster_tools() {
  download "$github/k3d-io/k3d/releases/download/v$K3D_VERSION/k3d-linux-amd64" "$K3D_SHA256" bin/k3d
  download "https://dl.k8s.io/release/v$KUBECTL_VERSION/bin/linux/amd64/kubectl" "$KUBECTL_SHA256" bin/kubectl
  download "$github/argoproj/argo-cd/releases/download/$ARGOCD_VERSION/argocd-linux-amd64" "$ARGOCD_CLI_SHA256" bin/argocd
  chmod +x "$tools"/bin/*
}

install_fonts() {
  download "$github/JetBrains/JetBrainsMono/releases/download/v$JETBRAINS_MONO_VERSION/JetBrainsMono-$JETBRAINS_MONO_VERSION.zip" "$JETBRAINS_MONO_SHA256" jetbrains-mono.zip
  unzip -qjo "$tools/jetbrains-mono.zip" 'fonts/ttf/JetBrainsMono-*.ttf' -d "$fonts"
  download "$github/dejavu-fonts/dejavu-fonts/releases/download/version_${DEJAVU_VERSION/./_}/dejavu-fonts-ttf-$DEJAVU_VERSION.zip" "$DEJAVU_SHA256" dejavu.zip
  unzip -qjo "$tools/dejavu.zip" '*/DejaVuSans.ttf' '*/DejaVuSansMono.ttf' -d "$fonts"
}

install_pillow() {
  python3 -m pip install --quiet --upgrade --target "$tools/python" --require-hashes --only-binary :all: -r "$tapes/requirements.txt"
  printf '#!/bin/sh\nPYTHONPATH=%q exec %q "$@"\n' "$tools/python" "$(PATH=${PATH//"$tools/bin:"/} command -v python3)" > "$tools/bin/python3"
  chmod +x "$tools/bin/python3"
}

download() {
  curl -sSfL --retry 3 -o "$tools/$3" "$1"
  echo "$2  $tools/$3" | sha256sum --check --quiet
}

unpack_program() {
  tar -xzf "$tools/$1" -C "$tools/bin" --strip-components=1 --wildcards "*/$2"
}

tools=$(realpath -m "${1:?usage: install-picture-tools.sh <folder>}")
fonts=${XDG_DATA_HOME:-$HOME/.local/share}/fonts/argonaut-pictures
install_picture_tools
