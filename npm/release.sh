#!/usr/bin/env bash
# Run only on the protected release runner. Neither the package tarballs nor
# the original tag supply executable publication code.
set -euo pipefail

: "${RUNNER_TEMP:?}" "${VERSION:?}" "${SOURCE_SHA:?}"
packages="$RUNNER_TEMP/release-candidate/npm"

case "${1:-}" in
  prepare)
    # Node's bundled npm 11.19 supports OIDC for publish but not dist-tag.
    # Install the verified npm archive for this job only, without lifecycle scripts.
    cli="$(mktemp -d "$RUNNER_TEMP/npm-cli.XXXXXX")"
    curl --fail --silent --show-error --retry 3 --max-time 90 \
      https://registry.npmjs.org/npm/-/npm-11.21.3.tgz -o "$cli/npm.tgz"
    digest="$(openssl dgst -sha512 -binary "$cli/npm.tgz" | openssl base64 -A)"
    if [[ "$digest" != '5Cf+jE+XctbhH/zjOOqXC+ity7eec/Tkk4Ql38tf6w+1htp2wYPHmE4c1R1Es3DY227Ac14+SLrlYJwkBicbTg==' ]]; then
      echo "::error::npm CLI archive failed integrity check" >&2
      exit 1
    fi
    tar -xzf "$cli/npm.tgz" -C "$cli"
    ln -s "$cli/package/bin/npm-cli.js" "$cli/npm"
    test "$("$cli/npm" --version)" = 11.21.3
    echo "$cli" >> "${GITHUB_PATH:?}"
    node npm/publish-candidate.mjs "$packages" "$VERSION" "$SOURCE_SHA" --preflight
    ;;
  publish)
    test "$(npm --version)" = 11.21.3
    RELEASE_TAG="npm-v$VERSION" APPROVED_SHA="$SOURCE_SHA" VERIFY_RELEASE_CHECKOUT=false \
      bash scripts/verify-release-tag.sh
    node npm/publish-candidate.mjs "$packages" "$VERSION" "$SOURCE_SHA" --publish
    EXPECTED_SHA="$SOURCE_SHA" node scripts/finalize-npm-official-release.mjs "$VERSION"
    ;;
  *) echo "usage: bash npm/release.sh prepare|publish" >&2; exit 2 ;;
esac
