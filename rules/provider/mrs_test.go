package provider

import (
	"bytes"
	"testing"

	P "github.com/metacubex/mihomo/constant/provider"
)

func TestConvertToMrsRejectsUnsupportedBehavior(t *testing.T) {
	var buf bytes.Buffer
	if err := ConvertToMrs([]byte("DOMAIN,example.com"), P.Classical, P.YamlRule, &buf); err == nil {
		t.Fatal("expected classical MRS conversion to be rejected")
	}
}
