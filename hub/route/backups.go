package route

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/metacubex/chi"
	"github.com/metacubex/chi/render"
	"github.com/metacubex/http"

	"github.com/metacubex/mihomo/hub/configmanager"
)

func backupRouter() http.Handler {
	r := chi.NewRouter()
	r.Get("/", listBackups)
	r.Post("/", createBackup)
	r.Post("/import", importBackup)
	r.Route("/{id}", func(r chi.Router) {
		r.Get("/download", downloadBackup)
		r.Post("/restore", restoreBackup)
		r.Delete("/", deleteBackup)
	})
	return r
}

func listBackups(w http.ResponseWriter, r *http.Request) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	backups, err := m.ListBackups()
	if err != nil {
		render.Status(r, http.StatusInternalServerError)
		render.JSON(w, r, newError(err.Error()))
		return
	}
	render.JSON(w, r, render.M{"backups": backups})
}

func createBackup(w http.ResponseWriter, r *http.Request) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if err := render.DecodeJSON(r.Body, &req); err != nil && !errors.Is(err, io.EOF) {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, ErrBadRequest)
		return
	}
	created, err := m.CreateLocalBackups(req.Reason)
	if err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "backup", "backup.create", req.Reason, "创建配置备份失败", err)
		return
	}
	recordAudit(r, "backup", "backup.create", req.Reason, fmt.Sprintf("创建 %d 个配置备份", len(created)), nil)
	render.JSON(w, r, render.M{"status": "ok", "backups": created})
}

func importBackup(w http.ResponseWriter, r *http.Request) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
	var imp configmanager.BackupImport
	if err := render.DecodeJSON(r.Body, &imp); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, ErrBadRequest)
		recordAudit(r, "backup", "backup.import", imp.Filename, "请求参数无效", err)
		return
	}
	meta, err := m.ImportBackup(imp)
	if err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "backup", "backup.import", imp.Filename, "导入备份失败", err)
		return
	}
	recordAudit(r, "backup", "backup.import", meta.ID, "导入备份 "+meta.Kind, nil)
	render.JSON(w, r, render.M{"status": "ok", "backup": meta})
}

func downloadBackup(w http.ResponseWriter, r *http.Request) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	id := getEscapeParam(r, "id")
	record, err := m.GetBackup(id)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, os.ErrNotExist) {
			status = http.StatusNotFound
		}
		render.Status(r, status)
		render.JSON(w, r, newError(err.Error()))
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="mihomo-backup-%s.json"`, id))
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(record)
}

func restoreBackup(w http.ResponseWriter, r *http.Request) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	id := getEscapeParam(r, "id")
	oldSecret := ""
	if svc := m.Service(); svc != nil {
		oldSecret = svc.Secret
	}
	meta, applied, err := m.RestoreBackup(ctx, id)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, os.ErrNotExist) || strings.Contains(err.Error(), "not found") {
			status = http.StatusNotFound
		}
		render.Status(r, status)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "backup", "backup.restore", id, "恢复备份失败", err)
		return
	}
	recordAudit(r, "backup", "backup.restore", meta.ID, fmt.Sprintf("恢复备份 %s（applied=%v）", meta.Kind, applied), nil)
	response := render.M{
		"status":  "ok",
		"applied": applied,
		"backup":  meta,
	}
	if meta.Kind == configmanager.BackupKindServiceConfig {
		newSecret := ""
		if svc := m.Service(); svc != nil {
			newSecret = svc.Secret
		}
		secretChanged, secretApplied, reauthRequired := applyServiceSecretChange(oldSecret, newSecret)
		response["restart-required"] = true
		response["secret-changed"] = secretChanged
		response["secret-applied"] = secretApplied
		response["reauth-required"] = reauthRequired
	}
	render.JSON(w, r, response)
}

func deleteBackup(w http.ResponseWriter, r *http.Request) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	id := getEscapeParam(r, "id")
	err := m.DeleteBackup(id)
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "not found") {
			status = http.StatusNotFound
		}
		render.Status(r, status)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "backup", "backup.delete", id, "删除备份失败", err)
		return
	}
	recordAudit(r, "backup", "backup.delete", id, "删除备份", nil)
	render.NoContent(w, r)
}
