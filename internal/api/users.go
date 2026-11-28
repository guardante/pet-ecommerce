package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

// createUserReq — тело запроса на регистрацию пользователя.
type createUserReq struct {
	Email string `json:"email"`
	Name  string `json:"name"`
}

// createUser обрабатывает POST /users — регистрация нового пользователя.
func (a *API) createUser(w http.ResponseWriter, r *http.Request) {
	var req createUserReq
	if err := decodeJSON(r, &req); err != nil {
		respondErr(w, err)
		return
	}

	user, err := a.users.Register(r.Context(), req.Email, req.Name)
	if err != nil {
		respondErr(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, user)
}

// getUserByEmail обрабатывает GET /users/{email}.
func (a *API) getUserByEmail(w http.ResponseWriter, r *http.Request) {
	email := chi.URLParam(r, "email")

	user, err := a.users.GetByEmail(r.Context(), email)
	if err != nil {
		respondErr(w, err)
		return
	}

	writeJSON(w, http.StatusOK, user)
}
