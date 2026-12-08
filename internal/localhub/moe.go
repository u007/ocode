package localhub

// shortcut: copied from the llama-b9777 model table. Update when the llama.cpp
// pin in internal/discovery/manifest.go moves. Upgrade: read expert_count from
// the GGUF header. A model whose GGUF architecture is a generic name such as
// "llama" with experts (Mixtral, for example) is not listed, so it gets no label.
var moeArchitectures = map[string]bool{
	"afmoe":          true,
	"bailingmoe":     true,
	"bailingmoe2":    true,
	"cohere2moe":     true,
	"dbrx":           true,
	"deepseek2":      true,
	"ernie4_5-moe":   true,
	"exaone-moe":     true,
	"glm4moe":        true,
	"gpt-oss":        true,
	"granitemoe":     true,
	"grok":           true,
	"grovemoe":       true,
	"hunyuan-moe":    true,
	"lfm2moe":        true,
	"llada-moe":      true,
	"llama4":         true,
	"nemotron_h_moe": true,
	"nomic-bert-moe": true,
	"olmoe":          true,
	"phimoe":         true,
	"qwen2moe":       true,
	"qwen35moe":      true,
	"qwen3moe":       true,
	"qwen3vlmoe":     true,
}

// IsMoEArchitecture reports whether arch is a GGUF architecture that llama.cpp
// builds as a mixture-of-experts model. An empty arch is not MoE.
func IsMoEArchitecture(arch string) bool {
	return moeArchitectures[arch]
}
