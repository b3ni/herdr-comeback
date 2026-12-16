#!/bin/sh
# Makes sure the version in herdr-plugin.toml has its vX.Y.Z tag on origin (Gitea) and in this clone, and prints the
# tag: sh scripts/tag-version.sh, from a clone of the Gitea repository.
#
# If origin does not have the tag, it is created on the current commit and pushed. If it does, it is fetched and stays
# where it is, so any later commit of the same version gets the same tag.
set -eu

version=$(sed -n 's/^version *= *"\([^"]*\)".*/\1/p' herdr-plugin.toml)
if [ -z "$version" ]; then
	echo "tag-version: herdr-plugin.toml has no version" >&2
	exit 1
fi
tag=v$version

existing=$(git ls-remote --tags origin "refs/tags/$tag")
if [ -n "$existing" ]; then
	git fetch -q origin "refs/tags/$tag:refs/tags/$tag"
else
	git tag "$tag"
	git push -q origin "refs/tags/$tag"
	echo "tag-version: created $tag" >&2
fi
echo "$tag"
