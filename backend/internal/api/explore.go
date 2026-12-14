package api

import (
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
)

// answer responde v o el error: 404 si no existe, 500 si no.
func answer(w http.ResponseWriter, v any, err error) {
	switch {
	case errors.Is(err, os.ErrNotExist):
		fail(w, http.StatusNotFound, "no existe")
	case err != nil:
		fail(w, http.StatusInternalServerError, err.Error())
	default:
		reply(w, v)
	}
}

func intParam(r *http.Request, name string, def, lo, hi int) int {
	n, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil {
		return def
	}
	return min(max(n, lo), hi)
}

func (s *Server) globalSearch(w http.ResponseWriter, r *http.Request) {
	res, err := s.Engine.GlobalSearch(r.URL.Query().Get("q"))
	answer(w, res, err)
}

func (s *Server) callTree(w http.ResponseWriter, r *http.Request) {
	g, err := s.Engine.CallTree(r.PathValue("p"), intParam(r, "arriba", 2, 0, 6), intParam(r, "abajo", 3, 0, 8), r.URL.Query().Get("archivos") != "0")
	answer(w, g, err)
}

func (s *Server) traceField(w http.ResponseWriter, r *http.Request) {
	t, err := s.Engine.TraceField(strings.ToUpper(r.PathValue("p")), r.PathValue("campo"))
	answer(w, t, err)
}

func (s *Server) jobs(w http.ResponseWriter, _ *http.Request) {
	j, err := s.Engine.JobList()
	answer(w, j, err)
}

func (s *Server) job(w http.ResponseWriter, r *http.Request) {
	j, err := s.Engine.Job(r.PathValue("j"))
	answer(w, j, err)
}

func (s *Server) datasets(w http.ResponseWriter, r *http.Request) {
	d, err := s.Engine.Datasets(r.URL.Query().Get("q"))
	answer(w, d, err)
}

func (s *Server) dataset(w http.ResponseWriter, r *http.Request) {
	d, err := s.Engine.Dataset(r.PathValue("dsn"))
	answer(w, d, err)
}
