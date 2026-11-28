// Command coros-probe walks the real COROS MCP authorization once and prints what the tools answer,
// so the mapping is written from real data instead of guesses (SPEC §25, issue #154).
//
// It never prints the tokens: only their length and the account's region. Nothing is written to
// disk. Run it from `backend/`:
//
//	go run ./cmd/coros-probe
//
// The first lines give a URL to open in a browser; sign in to COROS, then paste back the whole
// callback URL (the one that reports « site inaccessible », that is expected: nothing listens on
// it). The probe then calls the read tools and prints their raw answers.
package main

import (
	"bufio"
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"stride/internal/corosmcp"
)

func main() {
	region := "eu"
	if len(os.Args) > 1 {
		region = os.Args[1]
	}
	redirect := "http://localhost:8765/callback"
	client := corosmcp.New(nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	fmt.Println("Diagnostic COROS MCP — rien n'est écrit sur le disque, les jetons ne sont jamais affichés.")
	authURL, err := client.Begin(ctx, corosmcp.OpenOptions{RedirectURL: redirect, Region: region})
	if err != nil {
		fail("ouverture de l'autorisation", err)
	}
	fmt.Println()
	fmt.Println("1. Ouvre cette URL dans un navigateur et autorise Stride :")
	fmt.Println()
	fmt.Println("   " + authURL)
	fmt.Println()
	fmt.Println("2. Le navigateur finit sur une page inaccessible du type « " + redirect + "?code=…&state=… ».")
	fmt.Println("   Colle ici l'URL complète de la barre d'adresse, puis Entrée :")
	fmt.Print("   > ")

	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		fail("lecture de l'URL de retour", err)
	}
	callback, err := url.Parse(strings.TrimSpace(line))
	if err != nil {
		fail("URL de retour illisible", err)
	}
	query := callback.Query()
	if query.Get("error") != "" {
		fail("autorisation refusée par COROS", fmt.Errorf("%s %s", query.Get("error"), query.Get("error_description")))
	}
	if query.Get("code") == "" || query.Get("state") == "" {
		fail("URL de retour incomplète", fmt.Errorf("paramètres code/state absents"))
	}

	fmt.Println()
	fmt.Println("→ échange du code…")
	tokens, err := client.Complete(ctx, query.Get("state"), query.Get("code"))
	if err != nil {
		fail("échange du code", err)
	}
	fmt.Printf("  · 🔗 autorisé (région %s, accès %d caractères, rafraîchissement %t, expire %s)\n",
		tokens.Region, len(tokens.AccessToken), tokens.RefreshToken != "", tokens.Expiry.Format(time.RFC3339))

	calls := []struct {
		tool string
		args map[string]any
	}{
		{"querySportRecords", map[string]any{"startDate": time.Now().AddDate(0, 0, -7).Format("20060102"), "limit": 5}},
		{"queryAvgHeartRate", map[string]any{"startDate": time.Now().AddDate(0, 0, -7).Format("20060102"), "endDate": time.Now().Format("20060102")}},
		{"queryRestingHeartRate", map[string]any{"startDate": time.Now().AddDate(0, 0, -7).Format("20060102"), "endDate": time.Now().Format("20060102")}},
		{"querySleepHrv", map[string]any{"startDate": time.Now().AddDate(0, 0, -7).Format("20060102"), "endDate": time.Now().Format("20060102")}},
		{"queryDailyHealthData", map[string]any{"startDate": time.Now().AddDate(0, 0, -2).Format("20060102"), "endDate": time.Now().Format("20060102")}},
	}

	for _, call := range calls {
		fmt.Println()
		fmt.Printf("→ %s %v\n", call.tool, call.args)
		text, structured, err := client.Call(ctx, tokens, call.tool, call.args)
		if err != nil {
			fmt.Printf("  ! échec : %v\n", err)
			continue
		}
		for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
			fmt.Println("  " + line)
		}
		if len(structured) > 0 {
			fmt.Printf("  [structuré] %s\n", truncate(string(structured), 2000))
		}
	}

	fmt.Println()
	fmt.Println("résultat : envoyez ces lignes (jamais vos identifiants ni un jeton).")
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}

func fail(step string, err error) {
	fmt.Printf("\n✗ %s : %v\n", step, err)
	fmt.Println("résultat : échec ❌ — envoyez ces lignes, jamais vos identifiants.")
	os.Exit(1)
}
