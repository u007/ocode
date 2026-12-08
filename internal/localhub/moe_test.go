package localhub

import "testing"

func TestIsMoEArchitecture(t *testing.T) {
	cases := map[string]bool{
		"qwen3moe": true,
		"gpt-oss":  true,
		"llama":    false,
		"granite":  false,
		"":         false,
	}
	for arch, want := range cases {
		if got := IsMoEArchitecture(arch); got != want {
			t.Errorf("IsMoEArchitecture(%q) = %v, want %v", arch, got, want)
		}
	}
}
