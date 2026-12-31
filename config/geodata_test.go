package config

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/metacubex/mihomo/component/geodata"
	"github.com/metacubex/mihomo/component/geodata/router"
	C "github.com/metacubex/mihomo/constant"
	"google.golang.org/protobuf/proto"
)

func TestCandidateGeoOptions(t *testing.T) {
	defer C.SetHomeDir(C.Path.HomeDir())
	C.SetHomeDir(t.TempDir())
	defer geodata.ClearGeoIPCache()
	old := geodata.CurrentOptions()
	enabled := geodata.GeoIpEnable()
	defer geodata.SetOptions(old)

	data, err := proto.Marshal(&router.GeoIPList{Entry: []*router.GeoIP{{
		CountryCode: "CN",
		Cidr:        []*router.CIDR{{Ip: []byte{192, 0, 2, 0}, Prefix: 24}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/geoip" || req.UserAgent() != "candidate-agent" {
			t.Errorf("request path %s, User-Agent %s", req.URL.Path, req.UserAgent())
		}
		w.Write(data)
	}))
	defer server.Close()
	raw := fmt.Sprintf(`geodata-mode: true
geodata-loader: standard
geosite-matcher: hybrid
geox-url:
  geoip: %s/geoip
global-ua: candidate-agent
rules:
  - "AND,((GEOIP,CN),(NETWORK,TCP)),DIRECT"
  - MATCH,REJECT
`, server.URL)
	cfg, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if geodata.CurrentOptions() != old || enabled != geodata.GeoIpEnable() {
		t.Fatal("parsing changed the active geodata configuration")
	}
	geodata.SetOptions(cfg.GeoOptions())
	if !geodata.GeoIpEnable() || !geodata.GeodataMode() || geodata.LoaderName() != "standard" || geodata.SiteMatcherName() != "mph" {
		t.Fatal("parsed geodata settings were lost on activation")
	}
}
