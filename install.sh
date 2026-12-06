#!/bin/sh
set -eu

VERSION="${AGY_STATUSLINE_VERSION:-latest}"
INSTALL_DIR="${AGY_STATUSLINE_INSTALL_DIR:-$HOME/.local/bin}"
REPO="${AGY_STATUSLINE_REPO:-origincoder-org/agy-statusline}"

err() {
	printf 'error: %s\n' "$1" >&2
	exit 1
}

detect_os() {
	case "$(uname -s)" in
		Darwin) printf 'darwin' ;;
		Linux) printf 'linux' ;;
		*) err "Unsupported OS: $(uname -s). For Windows, use install.ps1." ;;
	esac
}

detect_arch() {
	case "$(uname -m)" in
		arm64 | aarch64) printf 'arm64' ;;
		x86_64 | amd64) printf 'amd64' ;;
		*) err "Unsupported architecture: $(uname -m) (supported: amd64, arm64)" ;;
	esac
}

download() {
	url="$1"
	dest="$2"
	if command -v curl >/dev/null 2>&1; then
		curl -fsSL --retry 3 --retry-delay 1 -o "$dest" "$url"
	elif command -v wget >/dev/null 2>&1; then
		wget -qO "$dest" "$url"
	else
		err "Neither curl nor wget is installed."
	fi
}

sha256_file() {
	file="$1"
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$file" | awk '{print $1}'
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "$file" | awk '{print $1}'
	elif command -v openssl >/dev/null 2>&1; then
		openssl dgst -sha256 "$file" | awk '{print $NF}'
	else
		err "No SHA256 utility found (need sha256sum, shasum, or openssl)."
	fi
}

OS="$(detect_os)"
ARCH="$(detect_arch)"
ASSET="agy-statusline_${OS}_${ARCH}.tar.gz"

if [ "$VERSION" = "latest" ]; then
	BASE_URL="https://github.com/${REPO}/releases/latest/download"
else
	BASE_URL="https://github.com/${REPO}/releases/download/${VERSION}"
fi

ARCHIVE_URL="${BASE_URL}/${ASSET}"
CHECKSUMS_URL="${BASE_URL}/checksums.txt"

TMP_DIR="$(mktemp -d)"
cleanup() {
	rm -rf "$TMP_DIR"
}
trap cleanup EXIT INT TERM

printf 'Downloading %s (%s/%s, %s)...\n' "$ASSET" "$OS" "$ARCH" "$VERSION"
download "$ARCHIVE_URL" "$TMP_DIR/$ASSET"
download "$CHECKSUMS_URL" "$TMP_DIR/checksums.txt"

EXPECTED="$(awk -v file="$ASSET" '$2 == file || $2 == ("*" file) { print $1; exit }' "$TMP_DIR/checksums.txt" | tr 'A-Z' 'a-z')"
if [ -z "$EXPECTED" ]; then
	err "Checksum entry for ${ASSET} not found in checksums.txt."
fi

ACTUAL="$(sha256_file "$TMP_DIR/$ASSET" | tr 'A-Z' 'a-z')"
if [ "$ACTUAL" != "$EXPECTED" ]; then
	err "SHA256 mismatch for ${ASSET}: expected ${EXPECTED}, got ${ACTUAL}"
fi
printf 'Verified SHA256 checksum.\n'

mkdir -p "$TMP_DIR/extract"
tar -xzf "$TMP_DIR/$ASSET" -C "$TMP_DIR/extract"
if [ ! -f "$TMP_DIR/extract/agy-statusline" ]; then
	err "agy-statusline binary not found inside ${ASSET}."
fi

mkdir -p "$INSTALL_DIR"
STAGE_BIN="${INSTALL_DIR}/.agy-statusline.tmp.$$"
cp "$TMP_DIR/extract/agy-statusline" "$STAGE_BIN"
chmod 0755 "$STAGE_BIN"
mv -f "$STAGE_BIN" "$INSTALL_DIR/agy-statusline"

printf 'Installed binary to %s/agy-statusline\n' "$INSTALL_DIR"
"$INSTALL_DIR/agy-statusline" install
