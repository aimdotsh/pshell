#!/bin/bash
# Build pshell packages from a committed revision against the Viva CI pin.
#
#   tools/release.sh [--ref REF] [--viva-dir PATH] [--viva-ref REF]
#                    [--out DIR] [--platforms mac,linux,windows] [--no-sign | --notarize]
#                    [--installer FILE] [--upload TAG [--notes FILE]]
#   tools/release.sh --check-dir DIR --version V [--platforms LIST] [--pubkey KEY] [--notarize]
#   tools/release.sh --sums TAG --expect-viva SHA [--pubkey KEY] [--notarize]
#   tools/release.sh --verify TAG --expect-viva SHA [--pubkey KEY] [--notarize]
#
# Local builds write SHA256SUMS for their selected platforms. A draft can
# receive packages from multiple build machines, then --sums checks the full
# matrix before uploading the combined manifest. --verify reads a GitHub
# release and applies the local file checks. None of these commands publishes
# a draft. --no-sign skips publisher credentials (macOS still seals the app
# ad hoc). --notarize requires Developer ID credentials and Apple tickets.
#
set -euo pipefail

here=$(cd "$(dirname "$0")/.." && pwd)
ref=HEAD viva_ref="" viva_dir="$here/../viva" out="" installer="" tag="" notes="" sums_tag="" platforms=""
release_repo=${GITHUB_REPOSITORY:-aimdotsh/pshell}
no_sign=0
notarize=0
verify_tag="" check_dir="" check_version="" pubkey="" expect_viva=""
while [ $# -gt 0 ]; do
	case "$1" in
	--ref) ref=$2; shift 2 ;;
	--viva-dir) viva_dir=$2; shift 2 ;;
	--no-sign) no_sign=1; shift ;;
	--notarize) notarize=1; shift ;;
	--viva-ref) viva_ref=$2; shift 2 ;;
	--out) out=$2; shift 2 ;;
	--platforms) platforms=$2; shift 2 ;;
	--installer) installer=$2; shift 2 ;;
	--upload) tag=$2; shift 2 ;;
	--notes) notes=$2; shift 2 ;;
	--sums) sums_tag=$2; shift 2 ;;
	--verify) verify_tag=$2; shift 2 ;;
	--check-dir) check_dir=$2; shift 2 ;;
	--version) check_version=$2; shift 2 ;;
	--pubkey) pubkey=$2; shift 2 ;;
	--expect-viva) expect_viva=$2; shift 2 ;;
	-h|--help) sed -n '2,/^set -euo/p' "$0" | sed '$d' | sed 's/^# \{0,1\}//'; exit 0 ;;
	*) echo "unknown argument: $1" >&2; exit 2 ;;
	esac
done

if [ "$no_sign" = 1 ] && [ "$notarize" = 1 ]; then
	echo "--no-sign and --notarize are incompatible" >&2
	exit 2
fi
if [ "$notarize" = 1 ]; then
	case ",${platforms:-mac,linux,windows}," in
	*,mac,*) ;;
	*) echo "--notarize requires the mac platform" >&2; exit 2 ;;
	esac
	if [ "$(uname -s)" != Darwin ]; then
		echo "--notarize requires macOS to verify Apple tickets" >&2
		exit 2
	fi
fi
for platform in ${platforms//,/ }; do
	case "$platform" in
	mac|linux|windows) ;;
	*) echo "unknown platform: $platform (mac, linux, windows)" >&2; exit 2 ;;
	esac
done

sums() { if command -v sha256sum >/dev/null 2>&1; then sha256sum "$@"; else shasum -a 256 "$@"; fi; }
manifest_version() { sed -n 's/^version *= *"\([^"]*\)".*/\1/p' "$here/viva.toml" | head -1; }

# List the expected package names without the manifests.
release_assets() {
	local version=$1 selected=${2:-mac,linux,windows} arch
	for arch in arm64 amd64; do
		case ",$selected," in
		*,mac,*)
			printf '%s\n' "pshell-$version-darwin-$arch.dmg" "pshell-$version-darwin-$arch.zip"
			;;
		esac
		case ",$selected," in
		*,linux,*)
			printf '%s\n' "pshell-$version-linux-$arch.tar.gz" "pshell_${version}_$arch.deb" \
				"pshell-$version-linux-$arch.PKGBUILD" "pshell-$version-linux-$arch.SRCINFO"
			;;
		esac
		case ",$selected," in
		*,windows,*)
			printf '%s\n' "pshell-$version-windows-$arch-setup.exe" "pshell-$version-windows-$arch.zip"
			;;
		esac
	done
}

write_checksums() {
	local dir=$1 version=$2 selected=${3:-mac,linux,windows} name
	local -a files=()
	while IFS= read -r name; do
		files+=("$name")
	done < <(release_assets "$version" "$selected")
	if [ -f "$dir/SIGNATURES" ]; then
		files+=(SIGNATURES)
	fi
	(cd "$dir" && sums "${files[@]}" > SHA256SUMS.tmp && mv SHA256SUMS.tmp SHA256SUMS)
}

# check_release_dir validates an exact package list, the checksums, and the
# signature manifest when one was supplied.
check_release_dir() {
	local dir=$1 version=$2 key=${3:-} selected=${4:-mac,linux,windows}
	local expected present names listed missing extra packages sigs
	names=$(release_assets "$version" "$selected")
	if [ -f "$dir/SIGNATURES" ]; then
		names=$(printf '%s\n' "$names" SIGNATURES)
	fi
	expected=$(printf '%s\n' "$names" SHA256SUMS | sort)
	present=$(cd "$dir" && ls -1 | sort)
	if [ "$expected" != "$present" ]; then
		missing=$(comm -23 <(printf '%s\n' "$expected") <(printf '%s\n' "$present"))
		extra=$(comm -13 <(printf '%s\n' "$expected") <(printf '%s\n' "$present"))
		[ -z "$missing" ] || printf '   missing packages or manifests:\n%s\n' "$missing" >&2
		[ -z "$extra" ] || printf '   unexpected files:\n%s\n' "$extra" >&2
		return 1
	fi
	listed=$(awk '{print $2}' "$dir/SHA256SUMS" | sort)
	if [ "$listed" != "$(printf '%s\n' "$names" | sort)" ]; then
		echo "   SHA256SUMS does not list exactly the packages of the release" >&2
		return 1
	fi
	if command -v sha256sum >/dev/null 2>&1; then
		(cd "$dir" && sha256sum -c --quiet SHA256SUMS) || return 1
	else
		(cd "$dir" && shasum -a 256 -c SHA256SUMS >/dev/null) || return 1
	fi
	if [ -f "$dir/SIGNATURES" ]; then
		packages=$(release_assets "$version" "$selected" | wc -l | tr -d ' ')
		sigs=$(wc -l <"$dir/SIGNATURES" | tr -d ' ')
		[ "$sigs" = "$packages" ] || { echo "   SIGNATURES has $sigs entries, want $packages" >&2; return 1; }
		local args=(-version "$version" -dir "$dir")
		[ -z "$key" ] || args+=(-pubkey "$key")
		(cd "$here" && go run ./tools/updatesign verify "${args[@]}") || return 1
	elif [ -n "$key" ]; then
		echo "   --pubkey requires a SIGNATURES manifest" >&2
		return 1
	fi
	# Existing packages bypass the build loop. Never report a checksum-only
	# result when the caller explicitly requested Gatekeeper and ticket checks.
	if [ "$notarize" = 1 ] && [ -n "$check_dir$verify_tag$sums_tag" ]; then
		local arch
		for arch in arm64 amd64; do
			bash "$here/tools/verify_macos_package.sh" "$dir" "$version" "$arch" 1 || return 1
		done
	fi
	echo "   verified $dir ($selected, pshell $version)"
}

# check_release_body TAG EXPECT_VIVA refuses a release whose title or notes are
# not what the workflow promises to publish.
check_release_body() {
	local tag=$1 want_viva=$2 body built
	if [ "$tag" != "v$(manifest_version)" ]; then
		echo "the release tag is $tag but viva.toml says version $(manifest_version): the tag must be v$(manifest_version)" >&2
		return 1
	fi
	body=$(gh release view "$tag" --repo "$release_repo" --json body --jq .body)
	if [ "$(gh release view "$tag" --repo "$release_repo" --json name --jq .name)" != "pshell $tag" ]; then
		echo "the release title is not \"pshell $tag\"" >&2
		return 1
	fi
	built=$(printf '%s\n' "$body" | sed -n 's/^Built against vivaui\/viva `\([0-9a-f]*\)`\.$/\1/p' | wc -l | tr -d ' ')
	if [ "$built" != 1 ]; then
		echo "the notes name $built Viva commits; exactly one \"Built against vivaui/viva <sha>.\" line belongs there" >&2
		return 1
	fi
	if [ "$(printf '%s\n' "$body" | sed -n 's/^Built against vivaui\/viva `\([0-9a-f]*\)`\.$/\1/p')" != "$want_viva" ]; then
		echo "the notes say this release was built against $(printf '%s\n' "$body" | sed -n 's/^Built against vivaui\/viva `\([0-9a-f]*\)`\.$/\1/p'), not $want_viva" >&2
		return 1
	fi
}

if [ -n "$check_dir" ]; then
	[ -n "$check_version" ] || { echo "--check-dir needs --version" >&2; exit 2; }
	check_release_dir "$check_dir" "$check_version" "$pubkey" "$platforms"
	exit 0
fi

if [ -n "$verify_tag" ]; then
	[ -n "$expect_viva" ] || { echo "--verify needs --expect-viva <sha>: the notes and the build must name the same frame" >&2; exit 2; }
	version=$(manifest_version)
	[ -n "$version" ] || { echo "no version in viva.toml" >&2; exit 1; }
	# The body is cheap to read and the assets are not: refuse a release whose
	# notes or title are wrong before downloading the matrix.
	check_release_body "$verify_tag" "$expect_viva"
	scratch=$(mktemp -d)
	trap 'rm -rf "$scratch"' EXIT
	gh release download "$verify_tag" --repo "$release_repo" --dir "$scratch"
	check_release_dir "$scratch" "$version" "$pubkey"
	if [ "$(gh release view "$verify_tag" --repo "$release_repo" --json isDraft --jq .isDraft)" = true ]; then
		echo "== draft $verify_tag verified; publishing it is the last step"
	else
		echo "== published $verify_tag verified against the matrix"
	fi
	exit 0
fi

if [ -n "$sums_tag" ]; then
	[ -n "$expect_viva" ] || { echo "--sums needs --expect-viva <sha>: the notes and the build must name the same frame" >&2; exit 2; }
	version=$(manifest_version)
	[ -n "$version" ] || { echo "no version in viva.toml" >&2; exit 1; }
	# A published release is final. Do not rewrite its manifests.
	[ "$(gh release view "$sums_tag" --repo "$release_repo" --json isDraft --jq .isDraft)" = true ] || {
		echo "$sums_tag is already published: a published release is never rewritten" >&2
		exit 1
	}
	scratch=$(mktemp -d)
	workdir=$(mktemp -d)
	trap 'rm -rf "$scratch" "$workdir"' EXIT
	gh release download "$sums_tag" --repo "$release_repo" --dir "$scratch" --pattern 'pshell*'
	if [ "$no_sign" = 0 ] && [ -n "${PSHELL_UPDATE_SIGNING_KEY:-}" ]; then
		key=$workdir/update.key
		(umask 077 && printf '%s\n' "$PSHELL_UPDATE_SIGNING_KEY" >"$key")
		(cd "$here" && go run ./tools/updatesign sign -key "$key" -version "$version" -dir "$scratch")
	elif [ "$(gh release view "$sums_tag" --repo "$release_repo" --json assets --jq 'any(.assets[]; .name == "SIGNATURES")')" = true ]; then
		gh release download "$sums_tag" --repo "$release_repo" --dir "$scratch" --pattern SIGNATURES
	fi
	write_checksums "$scratch" "$version"
	check_release_body "$sums_tag" "$expect_viva"
	check_release_dir "$scratch" "$version" "$pubkey"
	manifests=("$scratch/SHA256SUMS")
	if [ -f "$scratch/SIGNATURES" ]; then
		manifests+=("$scratch/SIGNATURES")
	fi
	gh release upload "$sums_tag" --repo "$release_repo" --clobber "${manifests[@]}"
	exit 0
fi

if [ -z "$platforms" ]; then
	if [ "$(uname -s)" = Darwin ]; then platforms=mac,linux,windows; else platforms=linux,windows; fi
fi
want() { case ",$platforms," in *",$1,"*) return 0 ;; *) return 1 ;; esac; }
if want mac && [ "$(uname -s)" != Darwin ]; then
	echo "the macOS packages are built on macOS; this is $(uname -s). Use --platforms linux,windows here" >&2
	exit 1
fi
viva_repo=$(cd "$viva_dir" 2>/dev/null && pwd) || { echo "Viva checkout missing at $viva_dir" >&2; exit 1; }

commit=$(git -C "$here" rev-parse --verify "$ref^{commit}")
commit_time=$(git -C "$here" show -s --format=%cI "$commit")
short=$(git -C "$here" rev-parse --short "$commit")
if [ -z "$viva_ref" ]; then
	viva_ref=$(git -C "$here" show "$commit:.github/workflows/tests.yml" | sed -n 's/^  VIVA_REF: *//p' | head -1)
	[ -n "$viva_ref" ] || { echo "the chosen revision has no Viva CI pin; use --viva-ref" >&2; exit 1; }
fi
viva_ref=$(git -C "$viva_repo" rev-parse --verify "$viva_ref^{commit}")
# The version of the commit being packaged, not of the working tree: --ref may
# name another commit while viva.toml is dirty or ahead.
version=$(git -C "$here" show "$commit:viva.toml" 2>/dev/null | sed -n 's/^version *= *"\([^"]*\)".*/\1/p' | head -1)
[ -n "$version" ] || { echo "no version in viva.toml at $short" >&2; exit 1; }
if [ -n "$tag" ] && [ "$tag" != "v$version" ]; then
	echo "the release tag is $tag but viva.toml says version $version: the tag must be v$version" >&2
	exit 1
fi
out=${out:-$here/build/release-$version}
mkdir -p "$out"
out=$(cd "$out" && pwd)
[ -z "$installer" ] || [ -f "$installer" ] || { echo "no such installer: $installer" >&2; exit 1; }
if [ -n "$installer" ] && [ -n "$tag" ]; then
	echo "--installer cannot be uploaded: a release asset must be built and verified here" >&2
	exit 1
fi

mkdir -p "$here/tmp"
work=$(mktemp -d "$here/tmp/release.XXXXXXXX")
cleanup() {
	git -C "$viva_repo" worktree remove --force "$work/viva" 2>/dev/null || true
	rm -rf "$work"
}
trap cleanup EXIT

echo "== pshell $version from $short ($platforms), Viva $viva_ref"
git -C "$viva_repo" worktree add -q --detach "$work/viva" "$viva_ref"
# Go 1.26 does not discover a linked worktree's .git file when stamping VCS
# information. A local shared clone has a real .git directory and the same
# committed source, without downloading or copying the object database.
git clone -q --shared --no-checkout "$here" "$work/pshell"
git -C "$work/pshell" checkout -q --detach "$commit"
(cd "$work/viva" && go build -o "$work/viva-cli" ./cmd/viva)

cd "$work/pshell"
# The Windows local terminal loads the bundled ConPTY pair from conpty/<arch>.
# The same files go into the installer and the portable zip; OpenConsole.exe
# matches the kernel architecture, so an x64 build also carries the arm64 host
# for Windows on ARM.
windows_conpty_files() {
	case "$1" in
	amd64) cat <<-'EOF'
	internal/localshell/conpty/LICENSE.txt=conpty/LICENSE.txt
	internal/localshell/conpty/x64/arm64/OpenConsole.exe=conpty/x64/arm64/OpenConsole.exe
	internal/localshell/conpty/x64/conpty.dll=conpty/x64/conpty.dll
	internal/localshell/conpty/x64/x64/OpenConsole.exe=conpty/x64/x64/OpenConsole.exe
	EOF
	;;
	arm64) cat <<-'EOF'
	internal/localshell/conpty/LICENSE.txt=conpty/LICENSE.txt
	internal/localshell/conpty/arm64/arm64/OpenConsole.exe=conpty/arm64/arm64/OpenConsole.exe
	internal/localshell/conpty/arm64/conpty.dll=conpty/arm64/conpty.dll
	EOF
	;;
	esac
}
build_package() {
	local target=$1 arch=$2 program
	shift 2
	program="$work/program-$target-$arch/pshell"
	[ "$target" != windows ] || program="$program.exe"
	# Build once, check the executable itself (including foreign targets), then
	# package those same bytes. Explicit returns also work inside the Windows
	# conditional below, where bash suppresses errexit inside called functions.
	"$work/viva-cli" build --target "$target" --arch "$arch" -o "$program" || return
	# Package uses a supplied program as it is, signature included, so the
	# Windows executable is signed here, before the check reads its bytes.
	[ "$target" != windows ] || [ "$no_sign" = 1 ] || "$work/viva-cli" sign --target windows --program "$program" || return
	go run ./tools/checkbuild -program "$program" -revision "$commit" -time "$commit_time" -target "$target" -arch "$arch" || return
	local -a conpty=() portable=() signing=()
	if [ "$target" = darwin ]; then
		# A linker signature covers only the executable. Seal the entire app
		# before Viva creates either archive, even for local builds.
		if [ "$notarize" = 1 ]; then
			signing+=(--notarize)
		elif [ "$no_sign" = 1 ] || [ -z "${APPLE_SIGNING_IDENTITY:-}${APPLE_CERTIFICATE:-}" ]; then
			# Viva imports an ambient certificate even with an explicit identity.
			local -x APPLE_CERTIFICATE=""
			signing+=(--sign-identity=-)
		fi
	elif [ "$no_sign" = 1 ]; then
		signing+=(--no-sign)
	fi
	if [ "$target" = windows ]; then
		local entry
		while IFS= read -r entry; do
			conpty+=(--file "$entry")
			portable+=(-file "$entry")
		done < <(windows_conpty_files "$arch")
		[ ${#conpty[@]} -gt 0 ] || { echo "   no conpty files for windows/$arch" >&2; return 1; }
	fi
	# The portable copy holds these same signed bytes (see internal/datadir).
	if [ "$target" = windows ]; then
		go run ./tools/portablezip -program "$program" -time "$commit_time" \
			-o "$out/pshell-$version-windows-$arch.zip" "${portable[@]+"${portable[@]}"}" || return
		# Entry names are stored uncompressed in the zip headers, so grep reads
		# them without an unzip, which a Windows runner's bash does not have.
		if ! grep -aq 'conpty/' "$out/pshell-$version-windows-$arch.zip"; then
			echo "   the portable zip is missing its conpty files" >&2
			return 1
		fi
	fi
	"$work/viva-cli" package --target "$target" --arch "$arch" --program "$program" "${conpty[@]+"${conpty[@]}"}" "${signing[@]+"${signing[@]}"}" "$@"
}
package() { build_package "$@" 2>&1 | sed 's/^/   /'; }

if want mac; then
	echo "== macOS"
	for arch in arm64 amd64; do
		package darwin "$arch" -o "$work/mac-$arch/pshell.app" --format zip,dmg
		bash "$here/tools/verify_macos_package.sh" "$work/mac-$arch" "$version" "$arch" "$notarize"
		cp "$work/mac-$arch/"pshell-*.zip "$work/mac-$arch/"pshell-*.dmg "$out/"
	done
fi
if want linux; then
	echo "== Linux"
	# PKGBUILD points to this project's versioned GitHub asset.
	for arch in amd64 arm64; do
		package linux "$arch" --format tar.gz,deb -o "$out"
		pkgbuild_dir=$work/pkgbuild-$arch
		mkdir -p "$pkgbuild_dir"
		release_url="https://github.com/$release_repo/releases/download/v$version/pshell-$version-linux-$arch.tar.gz"
		"$work/viva-cli" package --target linux --arch "$arch" \
			--program "$work/program-linux-$arch/pshell" \
			--format pkgbuild --pkgbuild-url "$release_url" -o "$pkgbuild_dir" \
			|| exit 1
		cp "$pkgbuild_dir/PKGBUILD" "$out/pshell-$version-linux-$arch.PKGBUILD"
		cp "$pkgbuild_dir/.SRCINFO" "$out/pshell-$version-linux-$arch.SRCINFO"
	done
fi
if want windows; then
	echo "== Windows"
	for arch in amd64 arm64; do
		if [ -n "$installer" ] && [ "$arch" = amd64 ]; then
			cp "$installer" "$out/"
			echo "   Windows amd64 installer copied from $installer"
			# The zip is made from a program built here, whatever made the installer.
			package windows "$arch" --format zip -o "$work/unused-zip-$arch"
		elif package windows "$arch" --format nsis -o "$out" 2>&1 | tee "$work/nsis-$arch.log"; then
			echo "   Windows $arch installer built"
		else
			echo "   no Windows $arch installer: $(tail -1 "$work/nsis-$arch.log" | cut -c1-110)"
			echo "   (makensis needs to work; a prebuilt amd64 installer can be passed with --installer)"
			exit 1
		fi
	done
fi

if [ "$no_sign" = 0 ] && [ -n "${PSHELL_UPDATE_SIGNING_KEY:-}" ] && [ -z "$tag" ]; then
	signing_key=$work/update.key
	(umask 077 && printf '%s\n' "$PSHELL_UPDATE_SIGNING_KEY" >"$signing_key")
	go run ./tools/updatesign sign -key "$signing_key" -version "$version" -dir "$out"
fi
write_checksums "$out" "$version" "$platforms"
check_release_dir "$out" "$version" "$pubkey" "$platforms"
echo "== packages in $out"
ls -l "$out" | awk 'NR>1 {printf "   %10d  %s\n", $5, $9}'

[ -n "$tag" ] || exit 0

cd "$here"

echo "== release $tag"
assets=("$out"/pshell*)
# Upload a manifest only when it covers every release package.
if want mac && want linux && want windows; then
	assets+=("$out/SHA256SUMS")
	[ ! -f "$out/SIGNATURES" ] || assets+=("$out/SIGNATURES")
fi
if gh release view "$tag" --repo "$release_repo" >/dev/null 2>&1; then
	[ "$(gh release view "$tag" --repo "$release_repo" --json isDraft --jq .isDraft)" = true ] || {
		echo "$tag is published; refusing to replace its assets" >&2
		exit 1
	}
	gh release upload "$tag" --repo "$release_repo" --clobber "${assets[@]}"
else
	if ! git -C "$here" branch -r --contains "$commit" | grep -q .; then
		echo "commit $short is not on any remote branch; push it first" >&2
		exit 1
	fi
	[ -n "$notes" ] || { echo "a release needs notes: pass --notes FILE (docs/releases/<version>.md)" >&2; exit 1; }
	gh release create "$tag" --repo "$release_repo" --draft --title "pshell $tag" --target "$commit" --notes-file "$notes" "${assets[@]}"
fi
echo "   draft assets uploaded. Use --sums and --verify before publishing."
