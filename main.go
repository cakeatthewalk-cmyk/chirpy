package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/cakeatthewalk-cmyk/chirpy.git/internal/auth"
	"github.com/cakeatthewalk-cmyk/chirpy.git/internal/database"
	"github.com/joho/godotenv"
	_ "github.com/lib/pq"
)

type apiConfig struct {
	fileserverHits atomic.Int32
	Queries        *database.Queries
	Platform       string
	Secret         string
}

type CreatedChirp struct {
	ID        uuid.UUID `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Body      string    `json:"body"`
	UserID    uuid.UUID `json:"user_id"`
}

type User struct {
	ID          uuid.UUID `json:"id"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	Email       string    `json:"email"`
	IsChirpyRed bool      `json:"is_chirpy_red"`
}

func main() {
	err := godotenv.Load()
	if err != nil {
		fmt.Println("Could not load configuration")
		return
	}
	dbURL := os.Getenv("DB_URL")
	db, err := sql.Open("postgres", dbURL)
	if err != nil {
		fmt.Println("Could not open connection")
		return
	}

	cfg := apiConfig{}
	cfg.Secret = os.Getenv("SECRET")
	cfg.Queries = database.New(db)
	cfg.Platform = os.Getenv("PLATFORM")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/healthz", handleHealth)
	mux.HandleFunc("GET /admin/metrics", cfg.handleMetrics)
	//mux.HandleFunc("POST /api/validate_chirp", handleValidateChirp)
	mux.HandleFunc("POST /admin/reset", cfg.handleReset)
	mux.HandleFunc("POST /api/users", cfg.handleAddUser)
	mux.HandleFunc("POST /api/chirps", cfg.handleSendChirp)
	mux.HandleFunc("GET /api/chirps/", cfg.handleRetrieveChirps)
	mux.HandleFunc("GET /api/chirps/{chirpID}", cfg.handleGetSingleChirp)
	mux.HandleFunc("POST /api/login", cfg.handleLogin)
	mux.HandleFunc("POST /api/refresh", cfg.handleRefresh)
	mux.HandleFunc("POST /api/revoke", cfg.handleRevoke)
	mux.HandleFunc("PUT /api/users", cfg.handleUpdateCredentials)
	mux.HandleFunc("DELETE /api/chirps/{chirpID}", cfg.handleDeleteChirp)
	mux.HandleFunc("POST /api/polka/webhooks", cfg.HandlePolkaPost)

	hdl := http.StripPrefix("/app", cfg.middlewareMetricsInc(http.FileServer(http.Dir("."))))
	mux.Handle("/app/", hdl)
	server := http.Server{
		Addr:         ":8080",
		Handler:      mux,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  120 * time.Second,
	}
	err = server.ListenAndServe()
	if err != nil {
		fmt.Printf("Error: %s", err)
	}
}

func handleHealth(rw http.ResponseWriter, req *http.Request) {
	rw.Header().Set("Content-Type", "text/plain; charset=utf-8")
	rw.WriteHeader(200)
	rw.Write([]byte("OK"))
}

func (cfg *apiConfig) handleUpdateCredentials(w http.ResponseWriter, req *http.Request) {
	type parameters struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	token, err := auth.GetBearerToken(req.Header)
	if err != nil {
		respondWithError(w, 401, err.Error())
		return
	}

	decoder := json.NewDecoder(req.Body)
	params := parameters{}
	err = decoder.Decode(&params)
	if err != nil {
		respondWithError(w, 401, "Incorrect email or password")
		return
	}

	userID, err := auth.ValidateJWT(token, cfg.Secret)
	if err != nil {
		respondWithError(w, 401, "Bad token")
		return
	}
	hp, err := auth.HashPassword(params.Password)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Problem hashing password")
		return
	}

	UEParams := database.UpdateEmailAndPasswordParams{Email: params.Email, HashedPassword: hp, ID: userID}

	err = cfg.Queries.UpdateEmailAndPassword(req.Context(), UEParams)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Problem updating password")
		return
	}
	user, err := cfg.Queries.GetUserFromID(req.Context(), userID)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Problem finding user")
		return
	}
	respondWithJSON(w, http.StatusOK, User{ID: user.ID, CreatedAt: user.CreatedAt, UpdatedAt: user.UpdatedAt, Email: user.Email})
}

func (cfg *apiConfig) handleRevoke(w http.ResponseWriter, req *http.Request) {
	token, err := auth.GetBearerToken(req.Header)
	if err != nil {
		respondWithError(w, 401, err.Error())
		return
	}

	err = cfg.Queries.RevokeRefreshToken(req.Context(), token)
	if err != nil {
		respondWithError(w, 500, err.Error())
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (cfg *apiConfig) handleRefresh(w http.ResponseWriter, req *http.Request) {
	type response struct {
		Token string `json:"token"`
	}
	token, err := auth.GetBearerToken(req.Header)
	if err != nil {
		respondWithError(w, 401, err.Error())
		return
	}
	userID, err := cfg.Queries.GetRefreshToken(req.Context(), token)
	if err != nil {
		respondWithError(w, 401, "Bad token")
		return
	}
	jwt, err := auth.MakeJWT(userID, cfg.Secret, time.Hour)
	if err != nil {
		respondWithError(w, 500, err.Error())
		return
	}

	respondWithJSON(w, http.StatusOK, response{Token: jwt})
}

func (cfg *apiConfig) middlewareMetricsInc(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg.fileserverHits.Add(1)

		log.Printf("%s %s", r.Method, r.URL.Path)
		next.ServeHTTP(w, r)
	})
}

func (cfg *apiConfig) handleMetrics(w http.ResponseWriter, req *http.Request) {
	hits := cfg.fileserverHits.Load()
	html := fmt.Sprintf("<html><body><h1>Welcome, Chirpy Admin</h1><p>Chirpy has been visited %d times!</p></body></html>", hits)

	w.Header().Set("Content-Type", "text/html")
	w.Write([]byte(html))
}

func (cfg *apiConfig) handleGetSingleChirp(w http.ResponseWriter, req *http.Request) {
	chirpIDstring := req.PathValue("chirpID")

	chirpID, err := uuid.Parse(chirpIDstring)
	if err != nil {
		respondWithError(w, 403, "invalid request")
		return
	}

	dc, err := cfg.Queries.GetSingleChirp(req.Context(), chirpID)
	if err != nil {
		respondWithError(w, 404, "chirp not found")
		return
	}
	respondWithJSON(w, 200, CreatedChirp{ID: dc.ID, CreatedAt: dc.CreatedAt, UpdatedAt: dc.UpdatedAt, Body: dc.Body, UserID: dc.UserID})
}

func (cfg *apiConfig) handleRetrieveChirps(w http.ResponseWriter, req *http.Request) {
	AuthorID := req.URL.Query().Get("author_id")
	Sort := req.URL.Query().Get("sort")
	type chirp struct {
		ID        uuid.UUID `json:"id"`
		CreatedAt time.Time `json:"created_at"`
		UpdatedAt time.Time `json:"updated_at"`
		Body      string    `json:"body"`
		UserID    uuid.UUID `json:"user_id"`
	}
	log.Printf("%v\n", AuthorID)
	chirps := []chirp{}
	dchirps := []database.Chirp{}
	var err error
	if AuthorID == "" {
		dchirps, err = cfg.Queries.RetrieveAllChirps(req.Context())
		if err != nil {
			respondWithError(w, 500, "update me")
			return
		}
	} else {
		userID, err := uuid.Parse(AuthorID)
		if err != nil {
			respondWithError(w, http.StatusBadRequest, "could not parse author")
			return
		}
		dchirps, err = cfg.Queries.RetrieveChirpsByAuthor(req.Context(), userID)
		if err != nil {
			respondWithError(w, http.StatusBadRequest, "could not retrieve chirps")
			return
		}
	}

	for _, dc := range dchirps {
		chirps = append(chirps,
			chirp{
				ID:        dc.ID,
				CreatedAt: dc.CreatedAt,
				UpdatedAt: dc.UpdatedAt,
				Body:      dc.Body,
				UserID:    dc.UserID,
			})
	}
	sort.Slice(chirps, func(i, j int) bool {
		if Sort == "desc" {
			return chirps[i].CreatedAt.After(chirps[j].CreatedAt)
		} else {
			return chirps[i].CreatedAt.Before(chirps[j].CreatedAt)
		}
	},
	)
	respondWithJSON(w, 200, chirps)
}

func (cfg *apiConfig) handleLogin(w http.ResponseWriter, req *http.Request) {
	type response struct {
		User
		Token        string `json:"token"`
		RefreshToken string `json:"refresh_token"`
	}

	type parameters struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	decoder := json.NewDecoder(req.Body)
	params := parameters{}
	err := decoder.Decode(&params)

	if err != nil {
		respondWithError(w, 401, "Incorrect email or password")
		return
	}

	du, err := cfg.Queries.GetPassword(req.Context(), params.Email)
	if err != nil {
		respondWithError(w, 401, "Incorrect email or password")
		return
	}

	ok, err := auth.CheckPasswordHash(params.Password, du.HashedPassword)
	if err != nil {
		respondWithError(w, 401, "Incorrect email or password")
		return
	}
	if !ok {
		respondWithError(w, 401, "Incorrect email or password")
		return
	}

	tk, err := auth.MakeJWT(du.ID, cfg.Secret, time.Hour)
	if err != nil {
		respondWithError(w, 500, "Could not create token")
		return
	}
	RandoNumbo := auth.MakeRefreshToken()

	par := database.CreateRefreshTokenParams{Token: RandoNumbo, UserID: du.ID, ExpiresAt: time.Now().UTC().Add(time.Hour * 24 * 60)}
	rt, err := cfg.Queries.CreateRefreshToken(req.Context(), par)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Could not create refresh token")
		return
	}
	respondWithJSON(
		w,
		200,
		response{
			User:         User{ID: du.ID, CreatedAt: du.CreatedAt, UpdatedAt: du.UpdatedAt, Email: du.Email, IsChirpyRed: du.IsChirpyRed},
			Token:        tk,
			RefreshToken: rt.Token})
}

func (cfg *apiConfig) handleAddUser(w http.ResponseWriter, req *http.Request) {
	type parameters struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}

	decoder := json.NewDecoder(req.Body)
	params := parameters{}

	err := decoder.Decode(&params)

	if err != nil {
		respondWithError(w, 500, "Something went wrong")
		return
	}
	hp, err := auth.HashPassword(params.Password)
	if err != nil {
		respondWithError(w, 403, "could not hash")
	}
	cuParams := database.CreateUserParams{Email: params.Email, HashedPassword: hp}
	user, err := cfg.Queries.CreateUser(req.Context(), cuParams)
	if err != nil {
		respondWithError(w, 500, "something went wrong")
		return
	}
	MyUser := User{ID: uuid.UUID(user.ID), CreatedAt: user.CreatedAt, UpdatedAt: user.UpdatedAt, Email: user.Email, IsChirpyRed: user.IsChirpyRed}
	respondWithJSON(w, 201, MyUser)
}

func (cfg *apiConfig) handleReset(w http.ResponseWriter, req *http.Request) {
	if cfg.Platform != "dev" {
		respondWithError(w, 403, "forbidden")
		return
	}

	err := cfg.Queries.DeleteEveryUser(req.Context())
	if err != nil {
		log.Printf("reset error: %v", err)
		respondWithError(w, 500, "could not delete")
		return
	}
	cfg.fileserverHits.Store(0)
	w.WriteHeader(http.StatusOK)
}

func (cfg *apiConfig) handleSendChirp(w http.ResponseWriter, req *http.Request) {
	type parameters struct {
		Body string `json:"body"`
	}
	token, err := auth.GetBearerToken(req.Header)
	if err != nil {
		respondWithError(w, 401, "Unauthorized")
		return
	}

	userID, err := auth.ValidateJWT(token, cfg.Secret)
	if err != nil {
		respondWithError(w, 401, "Unauthorized")
		return
	}

	decoder := json.NewDecoder(req.Body)
	params := parameters{}

	err = decoder.Decode(&params)

	if err != nil {
		respondWithError(w, 400, "Something went wrong")
		return
	}

	if len(params.Body) > 140 {
		respondWithError(w, 400, "Chirp is too long")
		return
	}

	clean := ReplaceBadWords(params.Body)

	pars := database.CreateChirpParams{Body: clean, UserID: userID}

	c, err := cfg.Queries.CreateChirp(req.Context(), pars)
	if err != nil {
		respondWithError(w, 500, "could not create chirp")
		return
	}
	chirpToWrite := CreatedChirp{ID: c.ID, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt, Body: c.Body, UserID: c.UserID}
	respondWithJSON(w, 201, chirpToWrite)
}

func (cfg *apiConfig) handleDeleteChirp(w http.ResponseWriter, req *http.Request) {
	token, err := auth.GetBearerToken(req.Header)

	if err != nil {
		respondWithError(w, 401, err.Error())
		return
	}

	userID, err := auth.ValidateJWT(token, cfg.Secret)
	if err != nil {
		respondWithError(w, 401, "Bad token")
		return
	}

	chirpIDstring := req.PathValue("chirpID")

	chirpID, err := uuid.Parse(chirpIDstring)
	if err != nil {
		respondWithError(w, 400, "invalid request")
		return
	}

	dc, err := cfg.Queries.GetSingleChirp(req.Context(), chirpID)
	if err != nil {
		respondWithError(w, 404, "chirp not found")
		return
	}

	if dc.UserID != userID {
		respondWithError(w, http.StatusForbidden, "Not your chirp to delete")
		return
	}

	err = cfg.Queries.DeleteChirp(req.Context(), chirpID)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (cfg *apiConfig) HandlePolkaPost(w http.ResponseWriter, req *http.Request) {
	type data struct {
		UserID uuid.UUID `json:"user_id"`
	}

	type parameters struct {
		Event string `json:"event"`
		Data  data   `json:"data"`
	}

	key, err := auth.GetAPIKey(req.Header)
	if err != nil {
		respondWithError(w, http.StatusUnauthorized, "No key present")
		return
	}

	secretKey := os.Getenv("POLKA_KEY")
	if key != secretKey {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	decoder := json.NewDecoder(req.Body)
	params := parameters{}

	err = decoder.Decode(&params)

	if err != nil {
		respondWithError(w, http.StatusBadRequest, "Something went wrong")
		return
	}

	if params.Event != "user.upgraded" {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	_, err = cfg.Queries.GetUserFromID(req.Context(), params.Data.UserID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			respondWithError(w, http.StatusNotFound, "User not found")
			return
		} else {
			respondWithError(w, http.StatusInternalServerError, "Problem getting the user")
			return
		}

	}

	err = cfg.Queries.UpgradeToChirpyRed(req.Context(), params.Data.UserID)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func ReplaceBadWords(msg string) string {
	BadWords := []string{"kerfuffle", "sharbert", "fornax"}
	TheWords := strings.Split(msg, " ")
	replaceWord := ""
	finalSlice := []string{}
	for _, w := range TheWords {
		replaceWord = w
		for _, b := range BadWords {
			if strings.ToLower(b) == strings.ToLower(w) {
				replaceWord = "****"
				continue
			}
		}
		finalSlice = append(finalSlice, replaceWord)
	}
	return strings.Join(finalSlice, " ")
}

func respondWithError(w http.ResponseWriter, code int, msg string) {
	type errorResponse struct {
		Error string `json:"error"`
	}

	errorMsg := errorResponse{Error: msg}

	respondWithJSON(w, code, errorMsg)
}

func respondWithJSON(w http.ResponseWriter, code int, payload interface{}) {
	json, err := json.Marshal(payload)
	if err != nil {
		log.Printf("Error marshalling JSON: %s", err)
		w.WriteHeader(500)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	w.Write(json)
}
