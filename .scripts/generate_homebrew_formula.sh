#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 2 ]]; then
  echo "Usage: $0 VERSION ARCHIVE_DIRECTORY" >&2
  exit 1
fi

version=$1
archives=$2
if [[ ! "$version" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
  echo "Invalid release version '$version'. Expected a numeric version such as 1.2.3." >&2
  exit 1
fi

archive="$archives/quack-$version-macos.tar.gz"
if [[ ! -s "$archive" ]]; then
  echo "Missing or empty archive '$archive'. Build or download the release archive first." >&2
  exit 1
fi
checksum=$(shasum -a 256 < "$archive")
checksum=${checksum%% *}

cat <<EOF_FORMULA
class Quack < Formula
  desc "Run debug actions in Android apps"
  homepage "https://github.com/duckduckgo/android-quack"
  url "https://github.com/duckduckgo/android-quack/releases/download/$version/quack-$version-macos.tar.gz"
  sha256 "$checksum"
  version "$version"
  license "Apache-2.0"

  depends_on :macos

  def install
    bin.install "quack"
    pkgshare.install "LICENSE.md", "THIRD_PARTY_NOTICES.md"
  end

  test do
    assert_equal "quack #{version}", shell_output("#{bin}/quack version").strip
  end
end
EOF_FORMULA
