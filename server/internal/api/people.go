package api

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/keptbox/keptbox/server/internal/faces"
	"github.com/keptbox/keptbox/server/internal/machine"
	"github.com/keptbox/keptbox/server/internal/preview"
)

// People: the faces in one's own photos, grouped (K1711, ADR 0039). Only the owner's, by their own routes.

func (s *server) people(w http.ResponseWriter, r *http.Request) {
	me := userFrom(r.Context()).ID
	if s.FacesOn == nil || !s.FacesOn.Load() {
		writeJSON(w, http.StatusOK, map[string]any{"available": false, "items": []any{}})
		return
	}
	// Turned off by the administrator: none shown, the names kept for when it is on again.
	if model, err := s.Drive.FacesModel(r.Context()); err == nil && model == "off" {
		writeJSON(w, http.StatusOK, map[string]any{"available": false, "off": true, "items": []any{}})
		return
	}
	if wanted, _, err := s.Drive.PhotoReading(r.Context(), me); err != nil {
		s.fail(w, r, err)
		return
	} else if !wanted {
		writeJSON(w, http.StatusOK, map[string]any{"available": false, "off": true, "items": []any{}})
		return
	}
	items, err := s.Drive.People(r.Context(), me, r.URL.Query().Get("hidden") == "1")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	done, total, err := s.Drive.FacesScanned(r.Context(), me)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"available": true, "scanned": done, "total": total, "items": items})
}

func (s *server) personPhotos(w http.ResponseWriter, r *http.Request) {
	items, err := s.Drive.PersonPhotos(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writePart(w, r, items)
}

func (s *server) updatePerson(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name   *string `json:"name"`
		Hidden *bool   `json:"hidden"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	me, id := userFrom(r.Context()).ID, r.PathValue("id")
	if in.Name != nil {
		if err := s.Drive.NamePerson(r.Context(), me, id, *in.Name); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	if in.Hidden != nil {
		if err := s.Drive.HidePerson(r.Context(), me, id, *in.Hidden); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) mergePerson(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Into string `json:"into"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if err := s.Drive.MergePeople(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"), in.Into); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) removeFromPerson(w http.ResponseWriter, r *http.Request) {
	if err := s.Drive.RemovePhotoFromPerson(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"), r.PathValue("node")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// facePicture answers a face cut out of its photo: the person's picture on the list.
func (s *server) facePicture(w http.ResponseWriter, r *http.Request) {
	size := 256
	if v := r.URL.Query().Get("size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || !preview.ValidSize(n) {
			writeError(w, http.StatusBadRequest, "bad_request", fmt.Sprintf("size must be one of %v", preview.Sizes))
			return
		}
		size = n
	}
	n, box, err := s.Drive.Face(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	release, err := s.Preview.Limit(r.Context()) // a picture decoded, like any other
	if err != nil {
		return // the client went away while waiting
	}
	defer release()
	data, err := s.Preview.FaceCrop(fmt.Sprintf("%s-%d", n.ID, n.Rev), box, size)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// A face's id changes with its photo: what it shows never does.
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age="+strconv.Itoa(int((30*24*time.Hour).Seconds()))+", immutable")
	w.Header().Add("Vary", "Cookie") // as with a photo's small picture
	w.Write(data)
}

// adminFaces says whether faces are found here, with which OpenCV, and the recognizer chosen (K1716).
func (s *server) adminFaces(w http.ResponseWriter, r *http.Request) {
	model, err := s.Drive.FacesModel(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	on, opencv := s.FacesOn != nil && s.FacesOn.Load(), ""
	if s.FacesOpenCV != nil {
		if v := s.FacesOpenCV.Load(); v != nil {
			opencv = *v
		}
	}
	out := map[string]any{"available": on, "opencv": opencv, "model": model}
	// The choice for this machine's memory, marked on the page and chosen at the setup (the owner, 2026-12-09).
	memory := machine.Memory()
	out["recommended"], out["memory"] = faces.Recommended(memory), memory
	// How the model's download goes, and how far the photos are read with it (K1740).
	if s.FacesStatus != nil {
		if name, done, total, failed := s.FacesStatus.StatusNow(); name != "" || failed != "" {
			out["download"] = map[string]any{"file": name, "done": done, "total": total, "error": failed}
		}
	}
	if done, total, err := s.Drive.FacesScannedAll(r.Context()); err == nil {
		out["scanned"], out["photos"] = done, total
	}
	writeJSON(w, http.StatusOK, out)
}

// adminSetFaces chooses the recognizer: "light" (SFace) or "arcface" (InsightFace's ArcFace), every photo
// read again with it, the names kept; or "off", none looked for (the owner, 2026-12-09).
func (s *server) adminSetFaces(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Model string `json:"model"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if err := s.Drive.SetFacesModel(r.Context(), in.Model); err != nil {
		s.fail(w, r, err)
		return
	}
	s.Log.Info("face model chosen", "by", userFrom(r.Context()).Username, "model", in.Model)
	w.WriteHeader(http.StatusNoContent)
}

// deletePerson forgets a person; with ?photos=trash their photos go to the trash too (K1727).
func (s *server) deletePerson(w http.ResponseWriter, r *http.Request) {
	trashed, err := s.Drive.DeletePerson(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"), r.URL.Query().Get("photos") == "trash")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"trashed": trashed})
}
