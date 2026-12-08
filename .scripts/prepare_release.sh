#!/usr/bin/env bash
set -euo pipefail

# Opens a stack of two pull requests for a release:
#   1. release/X.Y.Z sets VERSION_NAME to X.Y.Z and dates the changelog.
#   2. release/X.Y.Z-next-snapshot sets VERSION_NAME to the next snapshot.
# Merge both pull requests, then run tag_release.sh to tag the release commit.

cd "$(dirname "$0")/.."

if ! gh stack --help &>/dev/null; then
  echo "The gh stack extension is required: gh extension install github/gh-stack"
  exit 1
fi

if [[ $(git rev-parse --abbrev-ref HEAD) != trunk ]]; then
  echo "Release version can be prepared only from the trunk branch."
  exit 1
fi

if [[ -n "$(git status --porcelain)" ]]; then
  echo "Working tree is not clean. Aborting to avoid data loss."
  exit 1
fi

git fetch --quiet --tags origin trunk
if [[ $(git rev-parse HEAD) != $(git rev-parse origin/trunk) ]]; then
  echo "Local trunk differs from origin/trunk. Update it before preparing a release."
  exit 1
fi

# Before the first release there is no tag, and the bumps count from 0.0.0.
currentVersion=$(git tag --list '*.*.*' --sort=-v:refname | head -n 1)
currentVersion=${currentVersion:-0.0.0}
currentMajor=$(echo "$currentVersion" | cut -d. -f1)
currentMinor=$(echo "$currentVersion" | cut -d. -f2)
currentPatch=$(echo "$currentVersion" | cut -d. -f3)

echo "Quack $currentVersion:"

PS3=$"What do you want to do? "
options=("Bump major" "Bump minor" "Bump patch" "Quit")
select option in "${options[@]}"; do
  case $option in
  "Bump major")
    newVersion="$((currentMajor + 1)).0.0"
    break
    ;;
  "Bump minor")
    newVersion="$currentMajor.$((currentMinor + 1)).0"
    break
    ;;
  "Bump patch")
    newVersion="$currentMajor.$currentMinor.$((currentPatch + 1))"
    break
    ;;
  "Quit")
    exit 0
    ;;
  *)
    echo "Invalid option '$REPLY'."
    exit 0
    ;;
  esac
done

read -rp "Bump version from $currentVersion to $newVersion? [Y/n] " choice
case "$choice" in
[nN] | [nN][oO])
  echo "No"
  exit 0
  ;;
*) echo "Yes" ;;
esac

releaseBranch="release/$newVersion"
snapshotBranch="release/$newVersion-next-snapshot"
for branch in "$releaseBranch" "$snapshotBranch"; do
  if git show-ref --quiet "refs/heads/$branch" || git ls-remote --exit-code --heads origin "$branch" &>/dev/null; then
    echo "Branch $branch already exists. Remove it or finish that release first."
    exit 1
  fi
done

changelogFile="./CHANGELOG.md"
propertiesFile="./gradle.properties"
versionNameKey="VERSION_NAME"

gh stack init "$releaseBranch" >/dev/null

today=$(date +%F)
sed -i "" "s/## \[Unreleased\]/## \[Unreleased\]"$'\\\n\\\n'"## \[$newVersion\] - $today/g" $changelogFile
unreleasedLink="[Unreleased]: https:\/\/github.com\/duckduckgo\/android-quack\/compare\/$newVersion...HEAD"
newVersionLink="[$newVersion]: https:\/\/github.com\/duckduckgo\/android-quack\/releases\/tag\/$newVersion"
sed -i "" "s/^\[Unreleased\]: .*/$unreleasedLink"$'\\\n'"$newVersionLink/g" $changelogFile
sed -i "" "s/.*$versionNameKey.*/$versionNameKey=$newVersion/g" $propertiesFile
sed -i "" "s/com\.duckduckgo:android-quack:[^\"]*/com.duckduckgo:android-quack:$newVersion/g" ./README.md

git commit --quiet -am "Prepare for release $newVersion" -m "After merging, run .scripts/tag_release.sh to tag the merged commit."

gh stack add "$snapshotBranch" >/dev/null

newMajor="$(cut -d"." -f1 <<<"$newVersion")"
newMinor="$(cut -d"." -f2 <<<"$newVersion")"
newPatch="$(cut -d"." -f3 <<<"$newVersion")"
newSnapshotVersion="$newMajor.$newMinor.$((newPatch + 1))-SNAPSHOT"
sed -i "" "s/.*$versionNameKey.*/$versionNameKey=$newSnapshotVersion/g" $propertiesFile

git commit --quiet -am "Prepare next development version"

gh stack submit --auto --open

echo "
Release pull requests for $newVersion are open.
1. Merge the stack.
2. Run .scripts/tag_release.sh and push the tag it creates."
