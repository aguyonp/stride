package domainapi

import (
	"errors"
	"net/http"

	"stride/internal/corosmcp"
	"stride/internal/httpx"
)

// COROS MCP routes (§25, issue #154). Mounted only when the gateway exists: a build without it has
// no route at all, and a decommission is « delete the package, these routes and the tokens ».
//
// The callback is a browser redirect: COROS sends the user back with a code and the state it was
// given, and the session cookie identifies whose account to store. Nothing is read from a query
// parameter that could pick another user.

func registerCoros(mux *http.ServeMux, user func(string, http.HandlerFunc), a *api) {
	user("GET /api/integrations/coros", a.corosStatus)
	user("GET /api/integrations/coros/connect", a.corosConnect)
	user("GET /api/integrations/coros/callback", a.corosCallback)
	user("POST /api/integrations/coros/sync", a.corosSync)
	user("DELETE /api/integrations/coros", a.corosDisconnect)
}

// corosStatus answers the card: state, account, last sync, last failure. No network call.
func (a *api) corosStatus(w http.ResponseWriter, r *http.Request) {
	a.withUser(w, r, func(uid int64) {
		httpx.JSON(w, http.StatusOK, a.s.CorosStatus(r.Context(), uid))
	})
}

// corosConnect returns the COROS authorization URL to open.
func (a *api) corosConnect(w http.ResponseWriter, r *http.Request) {
	a.withUser(w, r, func(uid int64) {
		link, err := a.s.CorosBegin(r.Context(), uid)
		if err != nil {
			a.corosFail(w, err)
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]string{"url": link})
	})
}

// corosCallback completes the sign-in and returns the user to the settings.
func (a *api) corosCallback(w http.ResponseWriter, r *http.Request) {
	a.withUser(w, r, func(uid int64) {
		query := r.URL.Query()
		if refusal := query.Get("error"); refusal != "" {
			http.Redirect(w, r, "/settings?tab=integrations&coros=denied", http.StatusFound)
			return
		}
		if err := a.s.CorosComplete(r.Context(), uid, query.Get("state"), query.Get("code")); err != nil {
			// The account stays disconnected: the card explains why on return.
			http.Redirect(w, r, "/settings?tab=integrations&coros=failed", http.StatusFound)
			return
		}
		http.Redirect(w, r, "/settings?tab=integrations&coros=connected", http.StatusFound)
	})
}

// corosSync imports the activities of the window and reports what happened.
func (a *api) corosSync(w http.ResponseWriter, r *http.Request) {
	a.withUser(w, r, func(uid int64) {
		var body struct {
			Days int `json:"days"`
		}
		_ = httpx.Decode(w, r, &body, 1<<10) // an empty body means « the default window »
		result, err := a.s.CorosSync(r.Context(), uid, body.Days)
		if err != nil {
			a.corosFail(w, err)
			return
		}
		httpx.JSON(w, http.StatusOK, result)
	})
}

// corosDisconnect forgets the account and its tokens.
func (a *api) corosDisconnect(w http.ResponseWriter, r *http.Request) {
	a.withUser(w, r, func(uid int64) {
		if err := a.s.CorosDisconnect(r.Context(), uid); err != nil {
			a.corosFail(w, err)
			return
		}
		httpx.JSON(w, http.StatusNoContent, nil)
	})
}

// corosFail maps the gateway errors to HTTP, with a sentence the card can show as is.
func (a *api) corosFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, corosmcp.ErrNotConnected):
		httpx.Fail(w, http.StatusNotFound, httpx.CodeNotFound, "Aucun compte COROS connecté.")
	case errors.Is(err, corosmcp.ErrExpired):
		httpx.Fail(w, http.StatusUnauthorized, httpx.CodeUnauthorized,
			"Autorisation COROS expirée : reconnectez le compte.")
	case errors.Is(err, corosmcp.ErrDenied):
		httpx.Fail(w, http.StatusBadRequest, httpx.CodeBadRequest, "COROS a refusé l'autorisation.")
	case errors.Is(err, corosmcp.ErrNoRegion):
		httpx.Fail(w, http.StatusBadRequest, httpx.CodeBadRequest, "Région COROS inconnue.")
	default:
		httpx.Fail(w, http.StatusBadGateway, httpx.CodeProviderDown,
			"COROS n'a pas répondu comme prévu. Réessayez plus tard.")
	}
}
