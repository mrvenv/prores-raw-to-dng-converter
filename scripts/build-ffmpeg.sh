#!/usr/bin/env bash
# Builds the ffmpeg and ffprobe that rawconv bundles, from the official source
# tarball and the patches in scripts/ffmpeg-patches: static, LGPL, and limited
# to what the pipeline uses (the prores_raw decoder, the MOV demuxer, the audio
# codecs and the filters convert runs).
# Runs on macOS, Linux and MSYS2 MINGW64 on Windows.
#
# usage: scripts/build-ffmpeg.sh <output-dir>
#
# The output directory gets ffmpeg, ffprobe (".exe" on Windows),
# ffmpeg-LICENSE.txt, ffmpeg-SOURCE.txt and the patches; all but the binaries
# must ship with them (LGPL 2.1). See CONTRIBUTING.md, "Bundled ffmpeg".
set -euo pipefail

readonly FFMPEG_VERSION="9.0.2"
readonly FFMPEG_SHA256="8c3850283eb25fa026482078a04051e0be17347b09ef81a0849bec15a96e002e"
readonly FFMPEG_URL="https://ffmpeg.org/releases/ffmpeg-${FFMPEG_VERSION}.tar.xz"
# Fixes that FFMPEG_VERSION lacks, relative to the repository root.
readonly PATCH_DIR="scripts/ffmpeg-patches"
# The oldest macOS the bundled binaries run on.
readonly MACOS_MIN_VERSION="12.0"

# --disable-autodetect also turns off threading, which the prores_raw decoder
# needs to use more than one core: each platform enables its own back to it
# (THREAD_FLAG_POSIX, THREAD_FLAG_WINDOWS).
readonly THREAD_FLAG_POSIX="--enable-pthreads"
readonly THREAD_FLAG_WINDOWS="--enable-w32threads"

readonly CONFIGURE_FLAGS=(
	--disable-everything --disable-autodetect --disable-doc --disable-network
	--disable-x86asm --enable-static --disable-shared
	--enable-ffmpeg --enable-ffprobe --enable-swscale --enable-swresample
	--enable-decoder=prores_raw,aac,pcm_s16le,pcm_s16be,pcm_s24le,pcm_s24be,pcm_s32le,pcm_f32le
	--enable-encoder=rawvideo,pcm_s24le
	--enable-demuxer=mov
	--enable-muxer=rawvideo,data,wav
	--enable-protocol=file,pipe
	--enable-filter=scale,format,null,anull,aformat,aresample,trim,atrim
)

main() {
	if [[ $# -ne 1 ]]; then
		echo "usage: $0 <output-dir>" >&2
		exit 2
	fi
	local out_dir
	out_dir="$(mkdir -p "$1" && cd "$1" && pwd)"
	local repo_root
	repo_root="$(cd "$(dirname "$0")/.." && pwd)"
	local work_dir="${repo_root}/third_party/src"
	local tarball="${work_dir}/ffmpeg-${FFMPEG_VERSION}.tar.xz"
	local src_dir="${work_dir}/ffmpeg-${FFMPEG_VERSION}"

	mkdir -p "$work_dir"
	fetch_source "$tarball"
	rm -rf "$src_dir"
	tar -C "$work_dir" -xJf "$tarball"
	local patches=("${repo_root}/${PATCH_DIR}"/*.patch)
	apply_patches "$src_dir" "${patches[@]}"

	local flags=("${CONFIGURE_FLAGS[@]}")
	case "$(uname -s)" in
	Darwin)
		export MACOSX_DEPLOYMENT_TARGET="${MACOSX_DEPLOYMENT_TARGET:-$MACOS_MIN_VERSION}"
		flags+=("$THREAD_FLAG_POSIX")
		;;
	MINGW* | MSYS*)
		# Without -static the binaries need the MinGW runtime DLLs next to them.
		flags+=("$THREAD_FLAG_WINDOWS" --extra-ldflags=-static)
		;;
	*)
		flags+=("$THREAD_FLAG_POSIX")
		;;
	esac

	(
		cd "$src_dir"
		./configure "${flags[@]}"
		make -j"$(getconf _NPROCESSORS_ONLN)"
	)

	local exe_suffix=""
	[[ -f "${src_dir}/ffmpeg.exe" ]] && exe_suffix=".exe"
	cp "${src_dir}/ffmpeg${exe_suffix}" "${src_dir}/ffprobe${exe_suffix}" "$out_dir/"
	cp "${src_dir}/COPYING.LGPLv2.1" "${out_dir}/ffmpeg-LICENSE.txt"
	local patch_file
	for patch_file in "${patches[@]}"; do
		cp "$patch_file" "${out_dir}/ffmpeg-$(basename "$patch_file")"
	done
	write_source_note "${out_dir}/ffmpeg-SOURCE.txt" "${flags[*]}"
	if ! "${out_dir}/ffmpeg${exe_suffix}" -hide_banner -decoders | grep -q " prores_raw "; then
		echo "built ffmpeg has no prores_raw decoder" >&2
		exit 1
	fi
	echo "ffmpeg ${FFMPEG_VERSION} -> ${out_dir}"
}

# fetch_source downloads the tarball unless a copy with the pinned checksum is
# already there.
fetch_source() {
	local tarball="$1"
	if [[ -f "$tarball" ]] && [[ "$(sha256 "$tarball")" == "$FFMPEG_SHA256" ]]; then
		return
	fi
	curl -fsSL --retry 3 -o "$tarball" "$FFMPEG_URL"
	local actual
	actual="$(sha256 "$tarball")"
	if [[ "$actual" != "$FFMPEG_SHA256" ]]; then
		echo "checksum mismatch for ${FFMPEG_URL}: got ${actual}" >&2
		exit 1
	fi
}

# apply_patches stops the build when a patch does not fit, for example because
# a newer FFmpeg already has the fix.
#
# usage: apply_patches <source dir> <patch>...
apply_patches() {
	local src_dir="$1"
	shift
	local patch_file
	for patch_file in "$@"; do
		patch -d "$src_dir" -p1 --forward <"$patch_file"
	done
}

sha256() {
	if command -v sha256sum >/dev/null; then
		sha256sum "$1" | cut -d' ' -f1
	else
		shasum -a 256 "$1" | cut -d' ' -f1
	fi
}

# write_source_note records where the bundled binaries come from and how they
# were configured, as the LGPL requires for redistribution.
#
# usage: write_source_note <file> <configure flags>
write_source_note() {
	cat >"$1" <<EOF
The ffmpeg and ffprobe binaries in this package are FFmpeg ${FFMPEG_VERSION},
licensed under the GNU Lesser General Public License 2.1 (ffmpeg-LICENSE.txt).

Source: ${FFMPEG_URL}
SHA-256: ${FFMPEG_SHA256}
Changed with the ffmpeg-*.patch files next to this one (patch -p1).
Configured with: $2
EOF
}

main "$@"
