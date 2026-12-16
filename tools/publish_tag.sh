#!/usr/bin/env bash
# Publish only the three platform archives and manifest verified by provenance.
set -euo pipefail
: "${GH_REPO:?}" "${GITHUB_SHA:?}" "${GITHUB_REF_NAME:?}" "${RUNNER_TEMP:?}"
tag=$GITHUB_REF_NAME
[[ $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]
version=${tag#v}
notes="docs/releases/$version.md"
[[ $(sed -n 's/^version *= *"\([^"]*\)".*/\1/p' viva.toml) == "$version" ]]
grep -Fxq "const Current = \"$version\"" internal/update/update.go
viva=$(sed -n 's/^  VIVA_REF: *//p' .github/workflows/tests.yml)
[[ $viva =~ ^[0-9a-f]{40}$ ]]
grep -Fxq "Built against vivaui/viva \`$viva\`." "$notes"
git merge-base --is-ancestor "$GITHUB_SHA" origin/main
[[ $(gh api "repos/$GH_REPO/commits/$tag" --jq .sha) == "$GITHUB_SHA" ]]

packages="$RUNNER_TEMP/publish-$version"
mkdir "$packages"
for platform in mac linux windows; do
  source="$RUNNER_TEMP/incoming/pshell-$version-$platform"
  bash tools/release.sh --check-dir "$source" --version "$version" --platforms "$platform"
  cp "$source"/pshell* "$packages/"
done
cp "$RUNNER_TEMP/incoming/verified-checksums-$tag/SHA256SUMS" "$packages/"
bash tools/release.sh --check-dir "$packages" --version "$version"
# Never replace an existing public release, a preview draft, or conflicting bytes.
releases=$(gh api --paginate "repos/$GH_REPO/releases?per_page=100" --slurp)
release=$(jq -c --arg tag "$tag" 'add | map(select(.tag_name == $tag)) | first' <<<"$releases")
if [[ $release == null ]]; then
  gh release create "$tag" --verify-tag --draft --title "pshell $tag" --notes-file "$notes"
  release=$(gh api --paginate "repos/$GH_REPO/releases?per_page=100" --slurp |
    jq -ec --arg tag "$tag" 'add | map(select(.tag_name == $tag)) | first')
fi
jq -e --arg name "pshell $tag" '.draft and (.prerelease | not) and .name == $name' <<<"$release" >/dev/null
id=$(jq -er .id <<<"$release")
[[ $(gh release view "$tag" --json body --jq .body | tr -d '\r') == "$(cat "$notes")" ]]
cd "$packages"
missing=()
for file in *; do
  hash=$(sha256sum "$file" | cut -d' ' -f1)
  existing=$(jq -r --arg file "$file" '.assets[] | select(.name == $file) | .digest' <<<"$release")
  if [[ -z $existing ]]; then
    missing+=("$file")
  elif [[ $existing != "sha256:$hash" ]]; then
    echo "Conflicting draft asset: $file" >&2
    exit 1
  fi
done
if (( ${#missing[@]} )); then gh release upload "$tag" "${missing[@]}"; fi
remote=$(gh api "repos/$GH_REPO/releases/$id/assets?per_page=100")
diff -u <(sha256sum * | awk '{print $2 "\tsha256:" $1}' | sort) \
  <(jq -r '.[] | [.name, .digest] | @tsv' <<<"$remote" | sort)
jq -e 'all(.[]; .state == "uploaded")' <<<"$remote" >/dev/null
[[ $(gh api "repos/$GH_REPO/commits/$tag" --jq .sha) == "$GITHUB_SHA" ]]
gh release edit "$tag" --draft=false --latest
