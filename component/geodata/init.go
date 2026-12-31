package geodata

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/metacubex/mihomo/common/atomic"
	"github.com/metacubex/mihomo/component/dialer"
	mihomoHttp "github.com/metacubex/mihomo/component/http"
	"github.com/metacubex/mihomo/component/mmdb"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/log"
	"github.com/metacubex/mihomo/tunnel"

	"github.com/metacubex/http"
)

var (
	initGeoSite bool
	initGeoIP   int
	initASN     bool

	initGeoSiteMutex sync.Mutex
	initGeoIPMutex   sync.Mutex
	initASNMutex     sync.Mutex
)

// A disabled cold start parses rules to populate the dashboard. Missing
// databases must not trigger downloads until the user starts the proxy.
// This guard is used only before the external controller starts.
var offlineStartup atomic.Pointer[atomic.Bool]

func DeferStartupDownloads() func() bool {
	deferred := new(atomic.Bool)
	offlineStartup.Store(deferred)
	return func() bool {
		offlineStartup.Store(nil)
		return deferred.Load()
	}
}

func deferDownload() error {
	if deferred := offlineStartup.Load(); deferred != nil {
		deferred.Store(true)
		return fmt.Errorf("geodata initialization deferred until proxy startup")
	}
	return nil
}

func (o Options) downloadToPath(url string, path string) error {
	if err := deferDownload(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second*90)
	defer cancel()
	err := o.downloadToPathWith(ctx, url, path)
	if err == nil {
		return nil
	}
	// When the tunnel is active, the request goes through the current rules.
	// If that fails (e.g. the selected proxy is unreachable or REJECTed), retry
	// directly so geodata bootstrap still has a chance to succeed.
	if tunnel.Status() == tunnel.Suspend {
		return err
	}
	log.Warnln("Geodata download via tunnel failed: %s, retrying directly", err.Error())
	if directErr := o.downloadToPathWith(ctx, url, path, mihomoHttp.WithDialer(dialer.NewDialer())); directErr != nil {
		return fmt.Errorf("%w (direct retry failed: %v)", err, directErr)
	}
	return nil
}

func (o Options) downloadToPathWith(ctx context.Context, url string, path string, options ...mihomoHttp.Option) error {
	resp, err := mihomoHttp.HttpRequest(ctx, url, http.MethodGet, map[string][]string{"User-Agent": {o.UserAgent}}, nil, options...)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("unexpected HTTP status: %s", resp.Status)
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := io.Copy(tmp, resp.Body); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func InitGeoSite() error { return CurrentOptions().InitGeoSite() }

func (o Options) InitGeoSite() error {
	// A bad candidate loader must not be mistaken for database corruption.
	if _, err := GetGeoDataLoader(o.Loader); err != nil {
		return err
	}
	if o.Usage != nil {
		o.Usage.geoSite.Store(true)
	}
	initGeoSiteMutex.Lock()
	defer initGeoSiteMutex.Unlock()
	if _, err := os.Stat(C.Path.GeoSite()); os.IsNotExist(err) {
		log.Infoln("Can't find GeoSite.dat, start download")
		if err := o.downloadToPath(o.GeoSiteURL, C.Path.GeoSite()); err != nil {
			return fmt.Errorf("can't download GeoSite.dat: %s", err.Error())
		}
		log.Infoln("Download GeoSite.dat finish")
		initGeoSite = false
	}
	if !initGeoSite {
		if err := o.Verify(C.GeositeName); err != nil {
			log.Warnln("GeoSite.dat invalid, remove and download: %s", err)
			if err := deferDownload(); err != nil {
				return err
			}
			if err := os.Remove(C.Path.GeoSite()); err != nil {
				return fmt.Errorf("can't remove invalid GeoSite.dat: %s", err.Error())
			}
			if err := o.downloadToPath(o.GeoSiteURL, C.Path.GeoSite()); err != nil {
				return fmt.Errorf("can't download GeoSite.dat: %s", err.Error())
			}
		}
		initGeoSite = true
	}
	return nil
}

func InitGeoIP() error { return CurrentOptions().InitGeoIP() }

func (o Options) InitGeoIP() error {
	if o.Usage != nil {
		o.Usage.geoIP.Store(true)
	}
	initGeoIPMutex.Lock()
	defer initGeoIPMutex.Unlock()
	if o.Mode {
		if _, err := GetGeoDataLoader(o.Loader); err != nil {
			return err
		}
		if _, err := os.Stat(C.Path.GeoIP()); os.IsNotExist(err) {
			log.Infoln("Can't find GeoIP.dat, start download")
			if err := o.downloadToPath(o.GeoIPURL, C.Path.GeoIP()); err != nil {
				return fmt.Errorf("can't download GeoIP.dat: %s", err.Error())
			}
			log.Infoln("Download GeoIP.dat finish")
			initGeoIP = 0
		}

		if initGeoIP != 1 {
			if err := o.Verify(C.GeoipName); err != nil {
				log.Warnln("GeoIP.dat invalid, remove and download: %s", err)
				if err := deferDownload(); err != nil {
					return err
				}
				if err := os.Remove(C.Path.GeoIP()); err != nil {
					return fmt.Errorf("can't remove invalid GeoIP.dat: %s", err.Error())
				}
				if err := o.downloadToPath(o.GeoIPURL, C.Path.GeoIP()); err != nil {
					return fmt.Errorf("can't download GeoIP.dat: %s", err.Error())
				}
			}
			initGeoIP = 1
		}
		return nil
	}

	if _, err := os.Stat(C.Path.MMDB()); os.IsNotExist(err) {
		log.Infoln("Can't find MMDB, start download")
		if err := o.downloadToPath(o.MMDBURL, C.Path.MMDB()); err != nil {
			return fmt.Errorf("can't download MMDB: %s", err.Error())
		}
	}

	if initGeoIP != 2 {
		if !mmdb.Verify(C.Path.MMDB()) {
			log.Warnln("MMDB invalid, remove and download")
			if err := deferDownload(); err != nil {
				return err
			}
			if err := os.Remove(C.Path.MMDB()); err != nil {
				return fmt.Errorf("can't remove invalid MMDB: %s", err.Error())
			}
			if err := o.downloadToPath(o.MMDBURL, C.Path.MMDB()); err != nil {
				return fmt.Errorf("can't download MMDB: %s", err.Error())
			}
		}
		initGeoIP = 2
	}
	return nil
}

func InitASN() error { return CurrentOptions().InitASN() }

func (o Options) InitASN() error {
	if o.Usage != nil {
		o.Usage.asn.Store(true)
	}
	initASNMutex.Lock()
	defer initASNMutex.Unlock()
	if _, err := os.Stat(C.Path.ASN()); os.IsNotExist(err) {
		log.Infoln("Can't find ASN.mmdb, start download")
		if err := o.downloadToPath(o.ASNURL, C.Path.ASN()); err != nil {
			return fmt.Errorf("can't download ASN.mmdb: %s", err.Error())
		}
		log.Infoln("Download ASN.mmdb finish")
		initASN = false
	}
	if !initASN {
		if !mmdb.Verify(C.Path.ASN()) {
			log.Warnln("ASN invalid, remove and download")
			if err := deferDownload(); err != nil {
				return err
			}
			if err := os.Remove(C.Path.ASN()); err != nil {
				return fmt.Errorf("can't remove invalid ASN: %s", err.Error())
			}
			if err := o.downloadToPath(o.ASNURL, C.Path.ASN()); err != nil {
				return fmt.Errorf("can't download ASN: %s", err.Error())
			}
		}
		initASN = true
	}
	return nil
}

func GeoIpEnable() bool {
	return CurrentOptions().Usage.geoIP.Load()
}

func GeoSiteEnable() bool {
	return CurrentOptions().Usage.geoSite.Load()
}

func ASNEnable() bool {
	return CurrentOptions().Usage.asn.Load()
}
