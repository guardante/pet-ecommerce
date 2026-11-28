package api

import (
	"net/http"

	"pet-ecommerce/internal/auth"
	"pet-ecommerce/internal/domain"
)

// registerUserReq — тело запроса на регистрацию пользователя.
type registerUserReq struct {
	Email    string `json:"email"`
	Name     string `json:"name"`
	Password string `json:"password"`
}

// registerUser обрабатывает POST /users/register — регистрация нового пользователя.
//
//	@Summary Регистрация пользователя
//	@Description Создаёт пользователя с ролью user. Email нормализуется к нижнему регистру, пароль — минимум 8 символов.
//	@Tags users
//	@Accept json
//	@Produce json
//	@Param request body registerUserReq true "Данные регистрации"
//	@Success 201 {object} domain.User
//	@Failure 400 {object} ErrorResponse "Невалидный email, имя или короткий пароль"
//	@Failure 409 {object} ErrorResponse "Email уже занят"
//	@Router /users/register [post]
func (a *API) registerUser(w http.ResponseWriter, r *http.Request) {
	var req registerUserReq
	if err := decodeJSON(r, &req); err != nil {
		respondErr(w, err)
		return
	}

	user, err := a.users.Register(r.Context(), req.Email, req.Name, req.Password)
	if err != nil {
		respondErr(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, user)
}

// loginUserReq — тело запроса на вход.
type loginUserReq struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// loginResp — ответ на успешный вход: токен вместе с данными пользователя.
type loginResp struct {
	Token string      `json:"token"`
	User  domain.User `json:"user"`
}

// loginUser обрабатывает POST /users/login — выдача JWT по email и паролю.
//
//	@Summary Вход
//	@Description Проверяет email и пароль, возвращает JWT и данные пользователя. Ответ одинаков для «нет такого email» и «неверный пароль».
//	@Tags users
//	@Accept json
//	@Produce json
//	@Param request body loginUserReq true "Учётные данные"
//	@Success 200 {object} loginResp "Токен и пользователь"
//	@Failure 400 {object} ErrorResponse "Невалидное тело запроса"
//	@Failure 401 {object} ErrorResponse "Неверный email или пароль"
//	@Router /users/login [post]
func (a *API) loginUser(w http.ResponseWriter, r *http.Request) {
	var req loginUserReq
	if err := decodeJSON(r, &req); err != nil {
		respondErr(w, err)
		return
	}

	user, token, err := a.users.Login(r.Context(), req.Email, req.Password)
	if err != nil {
		respondErr(w, err)
		return
	}

	writeJSON(w, http.StatusOK, loginResp{Token: token, User: user})
}

// me обрабатывает GET /users/me — данные текущего пользователя из токена.
//
//	@Summary Текущий пользователь
//	@Description Возвращает пользователя, идентифицированного по JWT.
//	@Tags users
//	@Produce json
//	@Security BearerAuth
//	@Success 200 {object} domain.User
//	@Failure 401 {object} ErrorResponse "Токен отсутствует или невалиден"
//	@Failure 404 {object} ErrorResponse "Пользователь не найден"
//	@Router /users/me [get]
func (a *API) me(w http.ResponseWriter, r *http.Request) {
	// AuthRequired гарантирует наличие id в контексте; проверка — страховка
	// на случай, если маршрут случайно ушёл из-под middleware.
	userID, ok := auth.UserID(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	user, err := a.users.GetByID(r.Context(), userID)
	if err != nil {
		respondErr(w, err)
		return
	}

	writeJSON(w, http.StatusOK, user)
}
