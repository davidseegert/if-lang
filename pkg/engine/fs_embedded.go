//go:build embedded

package engine

import _ "embed"

//go:embed assets.blob
var embeddedBlob []byte

func init() {
	EmbeddedData = embeddedBlob
}
