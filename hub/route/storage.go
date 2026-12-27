package route

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/metacubex/mihomo/component/profile/cachefile"

	"github.com/metacubex/chi"
	"github.com/metacubex/chi/render"
	"github.com/metacubex/http"
)

const maxStorageKeySize = 64

func storageRouter() http.Handler {
	r := chi.NewRouter()
	r.Get("/", listStorage)
	r.Get("/{key}", getStorage)
	r.Put("/{key}", setStorage)
	r.Delete("/{key}", deleteStorage)
	return r
}

func listStorage(w http.ResponseWriter, r *http.Request) {
	entries, err := cachefile.Cache().ListStorage()
	if err != nil {
		render.Status(r, http.StatusInternalServerError)
		render.JSON(w, r, newError(err.Error()))
		return
	}
	render.JSON(w, r, render.M{"entries": entries})
}

func getStorage(w http.ResponseWriter, r *http.Request) {
	key := getEscapeParam(r, "key")
	data := cachefile.Cache().GetStorage(key)
	w.Header().Set("Content-Type", "application/json")
	if len(data) == 0 {
		w.Write([]byte("null"))
		return
	}
	w.Write(data)
}

func setStorage(w http.ResponseWriter, r *http.Request) {
	key := getEscapeParam(r, "key")
	if len(key) == 0 || len(key) > maxStorageKeySize {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError("storage key must be 1-64 bytes"))
		return
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, 1024*1024+1))
	if err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError(err.Error()))
		return
	}
	if len(data) > 1024*1024 {
		render.Status(r, http.StatusRequestEntityTooLarge)
		render.JSON(w, r, newError("payload exceeds 1MB limit"))
		return
	}
	if !json.Valid(data) {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError("payload must be valid JSON"))
		return
	}
	if err := cachefile.Cache().SetStorage(key, data); err != nil {
		render.Status(r, http.StatusInternalServerError)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "storage", "storage.update", key, "保存持久化存储键值失败", err)
		return
	}
	recordAudit(r, "storage", "storage.update", key, fmt.Sprintf("保存持久化存储键值（%d 字节）", len(data)), nil)
	render.NoContent(w, r)
}

func deleteStorage(w http.ResponseWriter, r *http.Request) {
	key := getEscapeParam(r, "key")
	if err := cachefile.Cache().DeleteStorage(key); err != nil {
		render.Status(r, http.StatusInternalServerError)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "storage", "storage.delete", key, "删除持久化存储键值失败", err)
		return
	}
	recordAudit(r, "storage", "storage.delete", key, "删除持久化存储键值", nil)
	render.NoContent(w, r)
}
