package localhub

import (
	"slices"
	"strings"
)

// officialOwners are model makers. Both lists are kept alphabetically sorted
// and lower-case; trust_test.go enforces that.
var officialOwners = []string{
	"alibaba-nlp",
	"baai",
	"deepseek-ai",
	"ggml-org",
	"google",
	"ibm-granite",
	"meta-llama",
	"microsoft",
	"mistralai",
	"nvidia",
	"openai",
	"paddlepaddle",
	"prism-ml",
	"qwen",
}

// converterOwners are well-known re-packagers of other people's weights.
var converterOwners = []string{
	"bartowski",
	"lmstudio-community",
	"mlx-community",
	"unsloth",
}

// OwnerTags returns the sorted trust tags for a repo owner. The result is a
// subset of "converter", "official" and "verified". The owner name is compared
// case-insensitively; verified comes from the organization overview endpoint.
func OwnerTags(owner string, verified bool) []string {
	tags := []string{}
	if verified {
		tags = append(tags, "verified")
	}
	name := strings.ToLower(owner)
	if slices.Contains(officialOwners, name) {
		tags = append(tags, "official")
	}
	if slices.Contains(converterOwners, name) {
		tags = append(tags, "converter")
	}
	slices.Sort(tags)
	return tags
}
