package route

import (
	"context"
	"strings"
	"time"

	"github.com/metacubex/chi"
	"github.com/metacubex/chi/render"
	"github.com/metacubex/http"

	"github.com/metacubex/mihomo/config"
	"github.com/metacubex/mihomo/hub/configmanager"
)

type serviceConfigUpdate struct {
	ExternalController            *string         `json:"external-controller"`
	ExternalControllerRoutingMark *int            `json:"external-controller-routing-mark"`
	ExternalControllerPipe        *string         `json:"external-controller-pipe"`
	ExternalControllerUnix        *string         `json:"external-controller-unix"`
	ExternalControllerTLS         *string         `json:"external-controller-tls"`
	ExternalControllerCors        *config.RawCors `json:"external-controller-cors"`
	ExternalUI                    *string         `json:"external-ui"`
	ExternalUIURL                 *string         `json:"external-ui-url"`
	ExternalUIName                *string         `json:"external-ui-name"`
	ExternalDohServer             *string         `json:"external-doh-server"`
	Secret                        *string         `json:"secret"`
}

func serviceRouter() http.Handler {
	r := chi.NewRouter()
	r.Get("/", getServiceConfig)
	r.Put("/", updateServiceConfig)
	return r
}

func configSourceRouter() http.Handler {
	r := chi.NewRouter()
	r.Get("/", getConfigSources)
	r.Route("/{name}", func(r chi.Router) {
		r.Put("/", updateConfigSource)
		r.Delete("/", deleteConfigSource)
		r.Post("/activate", activateConfigSource)
		r.Post("/refresh", refreshConfigSource)
	})
	return r
}

func getServiceConfig(w http.ResponseWriter, r *http.Request) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	svc := m.Service()
	if svc == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("service config is not initialized"))
		return
	}
	render.JSON(w, r, render.M{
		"service":          svc,
		"active":           svc.ActiveConfigSource,
		"current":          m.CurrentSource(),
		"explicit":         m.IsExplicit(),
		"home-dir":         m.HomeDir(),
		"service-path":     m.ServicePath(),
		"default-local":    m.DefaultLocalPath(),
		"sources":          m.SourcesStatus(),
		"restart-required": true,
	})
}

func updateServiceConfig(w http.ResponseWriter, r *http.Request) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	var update serviceConfigUpdate
	if err := render.DecodeJSON(r.Body, &update); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, ErrBadRequest)
		return
	}
	svc, err := m.CloneService()
	if err != nil {
		render.Status(r, http.StatusInternalServerError)
		render.JSON(w, r, newError(err.Error()))
		return
	}
	if update.ExternalController != nil {
		svc.ExternalController = strings.TrimSpace(*update.ExternalController)
	}
	if update.ExternalControllerRoutingMark != nil {
		svc.ExternalControllerRoutingMark = *update.ExternalControllerRoutingMark
	}
	if update.ExternalControllerPipe != nil {
		svc.ExternalControllerPipe = strings.TrimSpace(*update.ExternalControllerPipe)
	}
	if update.ExternalControllerUnix != nil {
		svc.ExternalControllerUnix = strings.TrimSpace(*update.ExternalControllerUnix)
	}
	if update.ExternalControllerTLS != nil {
		svc.ExternalControllerTLS = strings.TrimSpace(*update.ExternalControllerTLS)
	}
	if update.ExternalControllerCors != nil {
		svc.ExternalControllerCors = *update.ExternalControllerCors
	}
	if update.ExternalUI != nil {
		svc.ExternalUI = strings.TrimSpace(*update.ExternalUI)
	}
	if update.ExternalUIURL != nil {
		svc.ExternalUIURL = strings.TrimSpace(*update.ExternalUIURL)
	}
	if update.ExternalUIName != nil {
		svc.ExternalUIName = strings.TrimSpace(*update.ExternalUIName)
	}
	if update.ExternalDohServer != nil {
		svc.ExternalDohServer = strings.TrimSpace(*update.ExternalDohServer)
	}
	if update.Secret != nil {
		svc.Secret = *update.Secret
	}
	if err := m.UpdateServiceConfig(r.Context(), svc); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError(err.Error()))
		return
	}
	render.JSON(w, r, render.M{
		"status":           "ok",
		"restart-required": true,
	})
}

func getConfigSources(w http.ResponseWriter, r *http.Request) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	active := ""
	if svc := m.Service(); svc != nil {
		active = svc.ActiveConfigSource
	}
	render.JSON(w, r, render.M{
		"active":   active,
		"current":  m.CurrentSource(),
		"explicit": m.IsExplicit(),
		"sources":  m.SourcesStatus(),
	})
}

func getSourceName(r *http.Request) string {
	return getEscapeParam(r, "name")
}

func updateConfigSource(w http.ResponseWriter, r *http.Request) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	name := getSourceName(r)
	if strings.TrimSpace(name) == "" {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError("config source name is required"))
		return
	}
	var src config.ConfigSource
	if err := render.DecodeJSON(r.Body, &src); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, ErrBadRequest)
		return
	}
	src.Name = name
	if err := m.UpdateSource(src); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError(err.Error()))
		return
	}
	if r.URL.Query().Get("activate") == "true" {
		if err := m.ActivateSource(r.Context(), name); err != nil {
			render.Status(r, http.StatusBadGateway)
			render.JSON(w, r, newError(err.Error()))
			return
		}
	}
	render.JSON(w, r, render.M{"status": "ok"})
}

func deleteConfigSource(w http.ResponseWriter, r *http.Request) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	if err := m.DeleteSource(getSourceName(r)); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError(err.Error()))
		return
	}
	render.NoContent(w, r)
}

func activateConfigSource(w http.ResponseWriter, r *http.Request) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	name := getSourceName(r)
	if err := m.ActivateSource(r.Context(), name); err != nil {
		render.Status(r, http.StatusBadGateway)
		render.JSON(w, r, newError(err.Error()))
		return
	}
	render.JSON(w, r, render.M{"status": "ok", "active": name})
}

func refreshConfigSource(w http.ResponseWriter, r *http.Request) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	name := getSourceName(r)
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	if err := m.RefreshSource(ctx, name); err != nil {
		render.Status(r, http.StatusBadGateway)
		render.JSON(w, r, newError(err.Error()))
		return
	}
	render.JSON(w, r, render.M{"status": "ok", "source": name})
}
