#!/usr/bin/env bash
set -euo pipefail

# Tags the newest merged "Prepare for release X.Y.Z" commit on origin/trunk and
# prints the command that pushes the tag. Pushing the tag starts the release.
# Pass a version to tag an older release commit instead of the newest one.

cd "$(dirname "$0")/.."

if [[ $# -gt 1 ]]; then
  echo "Usage: $0 [VERSION]" >&2
  exit 1
fi

git fetch --quiet --tags origin trunk

versionPattern='(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)'
if [[ $# -eq 1 ]]; then
  version=$1
  if [[ ! "$version" =~ ^$versionPattern$ ]]; then
    echo "Invalid release version '$version'. Expected a numeric version such as 1.2.3." >&2
    exit 1
  fi
  grep="^Prepare for release ${version//./\\.}( \\(#[0-9]+\\))?$"
else
  grep="^Prepare for release $versionPattern( \\(#[0-9]+\\))?$"
fi

# Squash merges keep the pull request title as the subject and append its number.
commit=$(git log origin/trunk --extended-regexp --grep="$grep" --format=%H -n 1)
if [[ -z "$commit" ]]; then
  echo "No merged 'Prepare for release${version:+ $version}' commit found on origin/trunk." >&2
  echo "Merge the release pull request first." >&2
  exit 1
fi
subject=$(git log -1 --format=%s "$commit")
if [[ -z "${version:-}" ]]; then
  version=$(sed -E "s/^Prepare for release ($versionPattern).*/\\1/" <<<"$subject")
fi

if git rev-parse --quiet --verify "refs/tags/$version" >/dev/null; then
  echo "Tag $version already exists on $(git rev-parse --short "$version^{commit}")." >&2
  exit 1
fi

versionName=$(git show "$commit:gradle.properties" | sed -n 's/^VERSION_NAME=//p')
if [[ "$versionName" != "$version" ]]; then
  echo "Commit $(git rev-parse --short "$commit") has VERSION_NAME=$versionName, not $version." >&2
  exit 1
fi

echo "Release commit: $(git log -1 --format='%h %s' "$commit")"
read -rp "Tag it as $version? [Y/n] " choice
case "$choice" in
[nN] | [nN][oO])
  echo "No"
  exit 0
  ;;
esac

git tag -a "$version" -m "Version $version" "$commit"

echo "
Tagged $version. Push the tag to start the release:

  git push origin $version"
