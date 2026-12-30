#!/bin/sh
# Build the release archives and the Homebrew formula (DESIGN 14.1). It never tags or publishes: the Release
# workflow (.github/workflows/release.yml) runs it on a v* tag, then creates the GitHub Release and commits the
# formula to the tap repository superlucky84/homebrew-tap (Formula/wmux.rb).
#
#   scripts/release.sh 0.1.0
#
# RELEASE_DIST (default dist/VERSION), RELEASE_FORMULA (default dist/VERSION/wmux.rb) and RELEASE_ALLOW_DIRTY=1 exist
# for checks that must not touch the tree.
set -eu
VERSION=${1:?usage: scripts/release.sh VERSION (for example 0.1.0)}
case "$VERSION" in
  *[!0-9.]* | .* | *. | *..*) echo "version must look like 0.1.0" >&2; exit 2 ;;
esac
root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
# The release is built with a Go toolchain that has no known standard-library vulnerability (govulncheck,
# 2026-11-29: GO-2026-6859 is fixed in go1.27.4). Go fetches it into the module cache if it is not installed.
export GOTOOLCHAIN="${RELEASE_GO:-go1.27.4}"
echo "building with $(go version)"
if [ "${RELEASE_ALLOW_DIRTY:-}" != 1 ] && [ -n "$(git status --porcelain)" ]; then
  echo "the work tree is not clean; commit first (or RELEASE_ALLOW_DIRTY=1 for a check build)" >&2
  exit 1
fi
commit=$(git rev-parse --short=12 HEAD)
date=$(git log -1 --format=%cI HEAD)
dist=${RELEASE_DIST:-dist/$VERSION}
formula=${RELEASE_FORMULA:-$dist/wmux.rb}
rm -rf "$dist"
mkdir -p "$dist"
# wmux-notifier.app (universal) posts macOS notifications as wmux; Homebrew installs it in libexec.
notifier=$(mktemp -d)
trap 'rm -rf "$notifier"' EXIT
sh scripts/build-notifier.sh "$notifier" "$VERSION"
for arch in arm64 amd64; do
  name="wmux_${VERSION}_darwin_${arch}"
  mkdir -p "$dist/$name"
  CGO_ENABLED=0 GOOS=darwin GOARCH=$arch go build -trimpath \
    -ldflags "-s -w -X main.version=$VERSION -X main.commit=$commit -X main.date=$date" \
    -o "$dist/$name/wmux" ./cmd/wmux
  CGO_ENABLED=0 GOOS=darwin GOARCH=$arch go build -tags duo -trimpath -ldflags "-s -w" -o "$dist/$name/wmux-duo" ./cmd/wmux-duo
  cp LICENSE README.md "$dist/$name/"
  cp -R "$notifier/wmux-notifier.app" "$dist/$name/"
  tar -C "$dist" -czf "$dist/$name.tar.gz" "$name"
  rm -rf "${dist:?}/$name"
done
(cd "$dist" && shasum -a 256 wmux_*.tar.gz > checksums.txt)
sha() { awk -v f="wmux_${VERSION}_darwin_$1.tar.gz" '$2 == f { print $1 }' "$dist/checksums.txt"; }
arm=$(sha arm64)
intel=$(sha amd64)
base="https://github.com/superlucky84/wmux/releases/download/v$VERSION"
mkdir -p "$(dirname "$formula")"
cat > "$formula" <<RUBY
class Wmux < Formula
  desc "Control tower for AI agent CLI sessions in tmux"
  homepage "https://github.com/superlucky84/wmux"
  version "$VERSION"
  license "MIT"

  depends_on :macos
  depends_on "tmux"

  on_macos do
    on_arm do
      url "$base/wmux_${VERSION}_darwin_arm64.tar.gz"
      sha256 "$arm"
    end
    on_intel do
      url "$base/wmux_${VERSION}_darwin_amd64.tar.gz"
      sha256 "$intel"
    end
  end

  def install
    bin.install "wmux"
    libexec.install "wmux-duo"
    # Posts macOS notifications as wmux; the daemon finds it at ../libexec next to bin/wmux.
    libexec.install "wmux-notifier.app" if File.directory?("wmux-notifier.app")
  end

  def post_install
    # The notifier also registers itself before sending if no GUI session is available here.
    notifier = libexec/"wmux-notifier.app/Contents/MacOS/wmux-notifier"
    quiet_system notifier.to_s, "--register" if notifier.executable?
  end

  def caveats
    <<~EOS
      Start the control daemon (launchd):  brew services start wmux
      Check tmux, the agent CLIs and their logins:  wmux setup
      Add the tmux popup key (prefix + v by default):  wmux keys install
      Allow wmux's macOS notifications once:  wmux notify on macos && wmux notify test
      wmux never edits your tmux or agent CLI configuration files.
    EOS
  end

  service do
    run [opt_bin/"wmux", "daemon", "run"]
    environment_variables PATH: std_service_path_env
    keep_alive true
    log_path var/"log/wmux.log"
    error_log_path var/"log/wmux.log"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/wmux version --short")
  end
end
RUBY
echo "built $dist:"
cat "$dist/checksums.txt"
echo "wrote $formula"
echo "to publish: push the tag v$VERSION; the Release workflow uploads the archives and commits the formula to"
echo "superlucky84/homebrew-tap (docs/RELEASING.md has the manual steps)."
