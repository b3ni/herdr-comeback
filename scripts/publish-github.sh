#!/bin/sh
# Publishes a version of the plugin on GitHub: sh scripts/publish-github.sh vX.Y.Z, from a clone of the Gitea
# repository that has the tag.
#
# It takes the code of the tag without what only the author's setup needs (.claude/, .omni/, CLAUDE.md, .gitea/) and
# pushes it to main of GitHub as one commit, `Release vX.Y.Z`, on top of the last one, together with the tag vX.Y.Z
# (which starts the release workflow of GitHub). Commit and tag go in one atomic push, so GitHub never has a tag
# without its commit. If GitHub already has the tag, it does nothing.
#
# GITHUB_REMOTE is the repository to push to (default: b3ni/herdr-comeback on GitHub); GH_PUBLISH_TOKEN, a token with
# write access to it, goes in a request header and never in a URL, so that no error prints it.
set -eu

tag=${1:-}
case $tag in
v[0-9]*.[0-9]*.[0-9]*) ;;
*)
	echo "usage: sh scripts/publish-github.sh vX.Y.Z" >&2
	exit 2
	;;
esac
remote=${GITHUB_REMOTE:-https://github.com/b3ni/herdr-comeback.git}
excluded=".claude .omni CLAUDE.md .gitea"

github() {
	if [ -n "${GH_PUBLISH_TOKEN:-}" ]; then
		auth=$(printf 'x-access-token:%s' "$GH_PUBLISH_TOKEN" | base64 | tr -d '\n')
		git -c "http.extraHeader=Authorization: Basic $auth" "$@"
	else
		git "$@"
	fi
}

commit=$(git rev-parse -q --verify "refs/tags/$tag^{commit}") || {
	echo "publish-github: this repository has no tag $tag" >&2
	exit 1
}

existing=$(github ls-remote --tags "$remote" "refs/tags/$tag")
if [ -n "$existing" ]; then
	echo "publish-github: GitHub already has $tag, nothing to do"
	exit 0
fi

# The commit goes on top of main of GitHub, if it has one.
heads=$(github ls-remote --heads "$remote" refs/heads/main)
parent=
if [ -n "$heads" ]; then
	parent=${heads%%[[:space:]]*}
	github fetch -q "$remote" refs/heads/main
fi

# The tree of the tag without the excluded paths, built in a temporary index so the working tree is not touched.
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
GIT_INDEX_FILE=$tmp/index
export GIT_INDEX_FILE
git read-tree "$commit"
# shellcheck disable=SC2086 # the excluded paths have no spaces
git rm -r -q --cached --ignore-unmatch -- $excluded
tree=$(git write-tree)
unset GIT_INDEX_FILE

name=$(git log -1 --format=%an "$commit")
email=$(git log -1 --format=%ae "$commit")
GIT_AUTHOR_NAME=$name GIT_AUTHOR_EMAIL=$email GIT_COMMITTER_NAME=$name GIT_COMMITTER_EMAIL=$email
export GIT_AUTHOR_NAME GIT_AUTHOR_EMAIL GIT_COMMITTER_NAME GIT_COMMITTER_EMAIL
new=$(git commit-tree "$tree" ${parent:+-p "$parent"} -m "Release $tag")

github push --atomic "$remote" "$new:refs/heads/main" "$new:refs/tags/$tag"
echo "publish-github: published $tag as $(printf %.7s "$new") on GitHub"
