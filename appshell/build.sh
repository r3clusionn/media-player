#!/bin/sh
# Builds media-player as a standalone program into build/dist:
#   media-player, appshell-helper, CEF (libcef.so, .pak, locales), the bundled
#   NSS/NSPR/xkbcommon, the libcups stand-in, and the Anime4K shaders.
#
# Usage: appshell/build.sh [--skip-web] [--install]
#   --skip-web  reuse web/ (the Denshi-mode frontend) from the last build
#   --install   copy build/dist to ~/.local/opt/media-player and link
#               ~/.local/bin/media-player
#
# Needs ~/src/apps/third_party (or THIRD_PARTY): cef/ (the CEF minimal build),
# runtime/ (Thorium's bundled libraries) and anime4k/.
set -eu
cd "$(dirname "$0")/.."
ROOT=$PWD
TP=${THIRD_PARTY:-$HOME/src/apps/third_party}
DIST=$ROOT/build/dist
SKIP_WEB=0 INSTALL=0
for a in "$@"; do
	case $a in
	--skip-web) SKIP_WEB=1 ;;
	--install) INSTALL=1 ;;
	*) echo "unknown option $a" >&2; exit 2 ;;
	esac
done

[ -f "$TP/cef/include/cef_version.h" ] || { echo "no CEF in $TP/cef" >&2; exit 1; }
[ -e third_party ] || ln -s "$TP" third_party
mkdir -p "$DIST"

echo "== libcups stand-in"
gcc -O2 -march=native -shared -fPIC -Wl,-soname,libcups.so.2 -o "$DIST/libcups.so.2" appshell/cups-stub/cups_stub.c
sh appshell/cups-stub/check-symbols.sh "$TP/cef/Release/libcef.so" "$DIST/libcups.so.2"

echo "== CEF runtime"
for f in "$TP"/cef/Release/* "$TP"/cef/Resources/*; do
	case $(basename "$f") in chrome-sandbox) continue ;; esac
	if [ -d "$f" ]; then rm -rf "$DIST/$(basename "$f")"; cp -al "$f" "$DIST/"
	else ln -f "$f" "$DIST/"; fi
done
for f in "$TP"/runtime/lib*.so* "$TP"/runtime/BUNDLED_VERSIONS; do
	case $(basename "$f") in libcef.so|libcups.so.2|libvk_swiftshader.so|libvulkan.so.1) continue ;; esac
	ln -f "$f" "$DIST/"
done
rm -rf "$DIST/anime4k"; mkdir -p "$DIST/anime4k"; ln -f "$TP"/anime4k/*.glsl "$DIST/anime4k/"

echo "== appshell-helper"
gcc -std=gnu11 -O2 -march=native -Wall -Wextra -Wno-unused-parameter \
	-DSHIM_JS_PATH="\"$ROOT/appshell/helper/shim.js\"" -I "$TP/cef" \
	appshell/helper/helper.c internal/appshell/mallinfo.c -o "$DIST/appshell-helper" \
	-L "$DIST" -lcef -Wl,--disable-new-dtags,-rpath,'$ORIGIN'

if [ $SKIP_WEB = 0 ]; then
	echo "== web UI (Denshi mode)"
	(cd seanime-web && [ -d node_modules ] || npm ci --no-audit --no-fund --loglevel=error)
	(cd seanime-web && npx env-cmd -f .env.denshi rsbuild build)
	rm -rf web && cp -a seanime-web/out-denshi web
fi

echo "== media-player"
GOAMD64=v4 CGO_ENABLED=1 go build -trimpath -tags=nosystray \
	-ldflags="-s -w -extldflags '-Wl,--disable-new-dtags,-rpath,\$ORIGIN'" \
	-o "$DIST/media-player" .

echo "built: $(du -sh "$DIST" | cut -f1) in $DIST"

if [ $INSTALL = 1 ]; then
	OPT=$HOME/.local/opt/media-player
	mkdir -p "$OPT" "$HOME/.local/bin"
	cp -a --remove-destination "$DIST"/. "$OPT"/
	# CEF ships with debug info (1.4 GB); the installed copy doesn't need it.
	# Only strip when it's still there: strip rewrites the file, which breaks the
	# reflink cp -a made and leaves a full 260 MB copy.
	if readelf -S "$OPT/libcef.so" | grep -q '\.debug_'; then
		strip --strip-unneeded "$OPT/libcef.so"
	fi
	ln -sfn "$OPT/media-player" "$HOME/.local/bin/media-player"
	echo "installed: $OPT, linked from ~/.local/bin/media-player"
fi
