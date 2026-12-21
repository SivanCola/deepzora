package service

import (
	"os"
	"strings"
	"testing"
)

func TestDesktopBuildLinksSharedSourceRevision(t *testing.T) {
	// Desktop and its CLI share the product docs revision. The CLI must also
	// identify itself as bundled so it cannot update independently of Desktop.
	data, err := os.ReadFile("../scripts/desktop-build.sh")
	if err != nil {
		t.Fatal(err)
	}
	script := string(data)
	for _, want := range []string{
		`SOURCE_REVISION="$(git -C "$ROOT" rev-parse --verify HEAD)"`,
		`SOURCE_REVISION="$SOURCE_REVISION+dirty"`,
		`product_docs_ldflags="-X github.com/SivanCola/deepzora/internal/productdocs.linkedVersion=$VERSION -X github.com/SivanCola/deepzora/internal/productdocs.linkedRevision=$SOURCE_REVISION"`,
		`cli_identity_ldflags="-X main.version=$VERSION -X main.gitCommit=$GIT_COMMIT -X main.buildTimeUTC=$BUILD_TIME_UTC -X github.com/SivanCola/deepzora/internal/cli.cliDistribution=desktop $product_docs_ldflags"`,
		`ldflags="-X main.version=$VERSION -X main.channel=$CHANNEL $product_docs_ldflags"`,
		`-ldflags="-s -w $cli_identity_ldflags"`,
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("desktop-build.sh does not preserve the shared build identity %q", want)
		}
	}

	revisionIndex := strings.Index(script, `SOURCE_REVISION="$(git -C "$ROOT" rev-parse --verify HEAD)"`)
	packagingMutationIndex := strings.Index(script, `node "$ROOT/desktop/packaging/package.mjs"`)
	if revisionIndex < 0 || packagingMutationIndex < 0 || revisionIndex >= packagingMutationIndex {
		t.Fatal("desktop-build.sh must capture the source revision before packaging the Electron shell")
	}
}
