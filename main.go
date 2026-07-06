package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

// Variables de version injectées par ldflags via le script de build
var (
	VersionM       = "0"
	GitCommitCount = "0"
	GitShortHash   = "unknown"
)

type TideInfo struct {
	Type   string `json:"type"`
	Time   string `json:"time"`
	Height string `json:"height"`
	Coeff  string `json:"coeff"`
}

type DayTides struct {
	Date  string     `json:"date"`
	Tides []TideInfo `json:"tides"`
}

func getTodayCacheKey() string {
	return time.Now().Format("2006-01-02")
}

func cleanPortName(input string) string {
	out := strings.ToUpper(input)
	out = strings.ReplaceAll(out, " ", "-")
	out = strings.ReplaceAll(out, "'", "-")

	replacer := strings.NewReplacer(
		"É", "E", "È", "E", "Ê", "E", "Ë", "E",
		"À", "A", "Â", "A",
		"Î", "I", "Ï", "I",
		"Ô", "O",
		"Û", "U", "Ü", "U",
		"Ç", "C",
	)
	out = replacer.Replace(out)
	return out
}

// Récupère le dossier de cache racine (~/.shom)
func getCacheDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return filepath.Join(home, ".shom")
}

func getCacheFilePath(portSlug string) string {
	cacheDir := getCacheDir()
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		log.Printf("⚠️ Impossible de créer le dossier de cache %s: %v", cacheDir, err)
		return filepath.Join(".", portSlug+".json")
	}
	return filepath.Join(cacheDir, portSlug+".json")
}

func loadCache(portSlug string) ([]DayTides, error) {
	cachePath := getCacheFilePath(portSlug)
	file, err := os.ReadFile(cachePath)
	if err != nil {
		return nil, err
	}

	var data []DayTides
	if err := json.Unmarshal(file, &data); err != nil {
		return nil, err
	}
	return data, nil
}

func saveCache(portSlug string, data []DayTides) {
	cachePath := getCacheFilePath(portSlug)
	jsonData, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(cachePath, jsonData, 0644)
}

// Liste le contenu du cache local
func listLocalCache() {
	cacheDir := getCacheDir()
	files, err := os.ReadDir(cacheDir)

	if err != nil || len(files) == 0 {
		fmt.Println("📂 Le cache local (~/.shom) est vide ou n'existe pas encore.")
		return
	}

	fmt.Println("\n=====================================================================")
	fmt.Println("│ PORTS ENREGISTRÉS LOCALEMENT (~/.shom)                            │")
	fmt.Println("=====================================================================")
	fmt.Printf("│ %-22s │ %-40s │\n", "Port", "Période de validité en cache")
	fmt.Println("---------------------------------------------------------------------")

	count := 0
	for _, f := range files {
		if !f.IsDir() && filepath.Ext(f.Name()) == ".json" {
			portSlug := strings.TrimSuffix(f.Name(), ".json")
			data, err := loadCache(portSlug)
			if err != nil || len(data) == 0 {
				continue
			}

			firstDate := shortenDate(data[0].Date)
			lastDate := shortenDate(data[len(data)-1].Date)

			validityPeriod := fmt.Sprintf("Du %s au %s", firstDate, lastDate)
			fmt.Printf("│ %-22s │ %-40s │\n", portSlug, validityPeriod)
			count++
		}
	}

	if count == 0 {
		fmt.Println("│ Aucun fichier de cache valide trouvé.                             │")
	}
	fmt.Println("=====================================================================")
}

// Parcourt le format textuel du SHOM pour tenter d'extraire la date au format 2006-01-02
// Utilisé pour vérifier l'expiration complète d'un fichier de cache
func parseShomDate(shomDate string) (time.Time, error) {
	months := map[string]string{
		"janvier": "01", "février": "02", "mars": "03", "avril": "04", "mai": "05", "juin": "06",
		"juillet": "07", "août": "08", "septembre": "09", "octobre": "10", "novembre": "11", "décembre": "12",
		"janv.": "01", "févr.": "02", "avr.": "04", "sept.": "09", "oct.": "10", "nov.": "11", "déc.": "12",
	}

	parts := strings.Fields(strings.ToLower(shomDate))
	// Attendu : [dimanche] 5 juillet [2026] ou [lun.] 6 [juil.] (on s'appuie sur le jour actuel pour l'année si absente)
	var dayStr, monthStr string
	if len(parts) >= 3 {
		dayStr = parts[1]
		monthStr = parts[2]
	} else if len(parts) == 2 {
		dayStr = parts[0]
		monthStr = parts[1]
	} else {
		return time.Time{}, fmt.Errorf("format de date inconnu")
	}

	// Nettoyage des points éventuels (ex: juil.)
	monthStr = strings.TrimSuffix(monthStr, ".")

	// Traduction du mois en numéro
	monthNum, ok := months[monthStr]
	if !ok {
		// Fallback rapide sur les premières lettres si besoin
		if len(monthStr) >= 4 {
			monthNum, ok = months[monthStr[:4]]
		}
		if !ok && len(monthStr) >= 3 {
			monthNum, ok = months[monthStr[:3]]
		}
		if !ok {
			return time.Time{}, fmt.Errorf("mois inconnu: %s", monthStr)
		}
	}

	if len(dayStr) == 1 {
		dayStr = "0" + dayStr
	}

	currentYear := time.Now().Format("2006")
	dateIso := fmt.Sprintf("%s-%s-%s", currentYear, monthNum, dayStr)

	return time.Parse("2006-01-02", dateIso)
}

// Supprime les fichiers dont la dernière date de marée est dépassée
func purgeExpiredCache() {
	cacheDir := getCacheDir()
	files, err := os.ReadDir(cacheDir)
	if err != nil || len(files) == 0 {
		fmt.Println("📂 Le cache est vide. Rien à purger.")
		return
	}

	fmt.Println("🧹 Analyse du cache pour suppression des données expirées...")
	today, _ := time.Parse("2006-01-02", getTodayCacheKey())
	purgedCount := 0

	for _, f := range files {
		if !f.IsDir() && filepath.Ext(f.Name()) == ".json" {
			portSlug := strings.TrimSuffix(f.Name(), ".json")
			data, err := loadCache(portSlug)
			if err != nil || len(data) == 0 {
				continue
			}

			// On extrait la toute dernière date disponible dans ce fichier de cache
			lastDayTide := data[len(data)-1]
			lastDate, err := parseShomDate(lastDayTide.Date)
			if err != nil {
				// En cas d'erreur de parsing, on ne supprime pas par sécurité
				continue
			}

			// Si la dernière date de prévision est strictement antérieure à aujourd'hui, le fichier est obsolète
			if lastDate.Before(today) {
				fullPath := filepath.Join(cacheDir, f.Name())
				if err := os.Remove(fullPath); err == nil {
					fmt.Printf("🗑️ Cache supprimé (obsolète depuis le %s) : %s\n", lastDate.Format("2006-01-02"), f.Name())
					purgedCount++
				}
			}
		}
	}

	if purgedCount == 0 {
		fmt.Println("✨ Aucun fichier obsolète trouvé. Tout votre cache est à jour !")
	} else {
		fmt.Printf("✅ Purge terminée. %d fichier(s) nettoyé(s).\n", purgedCount)
	}
}

// Fonction coeur de scraping (extraite pour être appelée par le refresh)
func fetchOnlineData(portSlug string) ([]DayTides, error) {
	url := fmt.Sprintf("https://maree.shom.fr/harbor/%s", portSlug)

	ctx, cancel := chromedp.NewContext(context.Background())
	defer cancel()

	ctx, cancelTimeout := context.WithTimeout(ctx, 25*time.Second)
	defer cancelTimeout()

	var htmlContent string
	portErrorChan := make(chan string, 1)

	chromedp.ListenTarget(ctx, func(ev interface{}) {
		if ev, ok := ev.(*network.EventResponseReceived); ok {
			if ev.Type == network.ResourceTypeDocument && ev.Response.URL == url {
				if ev.Response.Status == 404 {
					portErrorChan <- fmt.Sprintf("Erreur : Le port '%s' n'est pas reconnu par le SHOM.", portSlug)
				}
			}
		}
	})

	go func() {
		err := chromedp.Run(ctx,
			chromedp.Navigate(url),
			chromedp.WaitVisible(`table tbody tr td`, chromedp.ByQuery),
			chromedp.OuterHTML(`html`, &htmlContent),
		)
		if err != nil {
			return
		}
		close(portErrorChan)
	}()

	select {
	case errMsg, open := <-portErrorChan:
		if open && errMsg != "" {
			return nil, fmt.Errorf(errMsg)
		}
	case <-ctx.Done():
		if ctx.Err() == context.DeadlineExceeded {
			return nil, fmt.Errorf("délai d'attente dépassé (timeout)")
		}
	}

	var scrapedData []DayTides
	if htmlContent != "" {
		doc, err := goquery.NewDocumentFromReader(strings.NewReader(htmlContent))
		if err != nil {
			return nil, err
		}

		doc.Find("table").Each(func(i int, table *goquery.Selection) {
			dateTitle := strings.TrimSpace(table.Find("thead th.tide-title").Text())
			if dateTitle == "" {
				return
			}

			dateTitle = cleanDateTitle(dateTitle)
			day := DayTides{Date: dateTitle}

			table.Find("tbody tr").Each(func(j int, tr *goquery.Selection) {
				cells := tr.Find("td")
				if cells.Length() == 4 {
					day.Tides = append(day.Tides, TideInfo{
						Type:   strings.TrimSpace(cells.Eq(0).Text()),
						Time:   strings.TrimSpace(cells.Eq(1).Text()),
						Height: strings.TrimSpace(cells.Eq(2).Text()),
						Coeff:  strings.TrimSpace(cells.Eq(3).Text()),
					})
				}
			})

			if len(day.Tides) > 0 {
				scrapedData = append(scrapedData, day)
			}
		})
	}

	if len(scrapedData) == 0 {
		return nil, fmt.Errorf("aucune donnée extraite de la page")
	}

	return scrapedData, nil
}

// Met à jour l'intégralité des ports présents dans le cache
func refreshLocalCache() {
	cacheDir := getCacheDir()
	files, err := os.ReadDir(cacheDir)
	if err != nil || len(files) == 0 {
		fmt.Println("📂 Le cache est vide. Rien à rafraîchir.")
		return
	}

	fmt.Println("🔄 Lancement de la mise à jour globale du cache local...")
	successCount := 0

	for _, f := range files {
		if !f.IsDir() && filepath.Ext(f.Name()) == ".json" {
			portSlug := strings.TrimSuffix(f.Name(), ".json")
			fmt.Printf("🌐 [Mise à jour] Téléchargement pour : %s...\n", portSlug)

			newData, err := fetchOnlineData(portSlug)
			if err != nil {
				fmt.Printf("⚠️ Échec du rafraîchissement pour %s : %v\n", portSlug, err)
				continue
			}

			saveCache(portSlug, newData)
			fmt.Printf("💾 [OK] %s mis à jour avec succès.\n", portSlug)
			successCount++

			// Petite pause de courtoisie pour ne pas surcharger le serveur du SHOM à la chaîne
			time.Sleep(1 * time.Second)
		}
	}
	fmt.Printf("✅ Rafraîchissement terminé. %d port(s) synchronisé(s).\n", successCount)
}

func main() {
	daysFlag := flag.Int("jours", 1, "Nombre de jours à afficher (entre 1 et 7)")
	flag.IntVar(daysFlag, "j", 1, "Nombre de jours à afficher (entre 1 et 7) [alias]")

	versionFlag := flag.Bool("version", false, "Affiche la version du programme")
	flag.BoolVar(versionFlag, "v", false, "Affiche la version du programme [alias]")

	listFlag := flag.Bool("liste", false, "Liste les ports en cache locale et leur validité")
	flag.BoolVar(listFlag, "l", false, "Liste les ports en cache locale et leur validité [alias]")

	purgeFlag := flag.Bool("purge", false, "Supprime les fichiers de cache obsolètes")
	flag.BoolVar(purgeFlag, "p", false, "Supprime les fichiers de cache obsolètes [alias]")

	refreshFlag := flag.Bool("refresh", false, "Force la mise à jour internet de tous les fichiers du cache")
	flag.BoolVar(refreshFlag, "r", false, "Force la mise à jour internet de tous les fichiers du cache [alias]")

	flag.Parse()

	if *versionFlag {
		fmt.Printf("shom version %s.%s-%s\n", VersionM, GitCommitCount, GitShortHash)
		os.Exit(0)
	}

	if *listFlag {
		listLocalCache()
		os.Exit(0)
	}

	if *purgeFlag {
		purgeExpiredCache()
		os.Exit(0)
	}

	if *refreshFlag {
		refreshLocalCache()
		os.Exit(0)
	}

	portArgs := flag.Args()
	if len(portArgs) < 1 {
		fmt.Println("Erreur : Vous devez spécifier le nom d'un port.")
		fmt.Println("Usage : shom [-j jours] <nom_du_port>  OU  shom [-v | -l | -p | -r]")
		os.Exit(1)
	}

	daysToDisplay := *daysFlag
	if daysToDisplay < 1 || daysToDisplay > 7 {
		fmt.Fprintln(os.Stderr, "Erreur : Le nombre de jours doit être compris entre 1 et 7.")
		os.Exit(1)
	}

	rawPortName := strings.Join(portArgs, " ")
	portSlug := cleanPortName(rawPortName)

	var weeklyData []DayTides
	var loadedFromCache = false

	cachedData, err := loadCache(portSlug)
	if err == nil {
		cachePath := getCacheFilePath(portSlug)
		if info, errStat := os.Stat(cachePath); errStat == nil {
			if info.ModTime().Format("2006-01-02") == getTodayCacheKey() && len(cachedData) >= daysToDisplay {
				weeklyData = cachedData
				loadedFromCache = true
			}
		}
	}

	if !loadedFromCache {
		fmt.Printf("🌐 [Online] Connexion au SHOM pour le port de : %s...\n", strings.ToUpper(rawPortName))
		onlineData, err := fetchOnlineData(portSlug)

		if err != nil {
			// Gestion des modes dégradés / déconnexion
			if len(cachedData) > 0 {
				fmt.Fprintln(os.Stderr, "📶 Problème de connexion ou port inconnu. Utilisation du cache local disponible.")
				weeklyData = cachedData
			} else {
				fmt.Fprintf(os.Stderr, "Erreur lors de la récupération des données : %v\n", err)
				os.Exit(1)
			}
		} else {
			weeklyData = onlineData
			saveCache(portSlug, weeklyData)
		}
	} else {
		fmt.Printf("💾 [Offline] Données chargées depuis le cache local pour %s\n", strings.ToUpper(rawPortName))
	}

	if len(weeklyData) > daysToDisplay {
		weeklyData = weeklyData[:daysToDisplay]
	}

	if len(weeklyData) == 0 {
		fmt.Println("Aucune donnée de marée disponible.")
		return
	}

	// ... Reste du code d'affichage du tableau (inchangé) ...
	colWidth := 24
	tableWidth := 12 + (len(weeklyData)*colWidth + 1) + 2
	headerText := fmt.Sprintf("%s", strings.ToUpper(rawPortName))

	fmt.Println("\n" + strings.Repeat("=", tableWidth))
	fmt.Printf("│ %-*s │\n", tableWidth-4, headerText)
	fmt.Println(strings.Repeat("=", tableWidth))

	fmt.Print("│            ")
	for _, day := range weeklyData {
		fmt.Printf("│ %-*s ", colWidth-2, shortenDate(day.Date))
	}
	fmt.Println("│")
	fmt.Println(strings.Repeat("-", tableWidth))

	maxRows := 0
	for _, day := range weeklyData {
		if len(day.Tides) > maxRows {
			maxRows = len(day.Tides)
		}
	}

	for row := 0; row < maxRows; row++ {
		fmt.Printf("│ Marée n°%d  ", row+1)
		for _, day := range weeklyData {
			if row < len(day.Tides) {
				t := day.Tides[row]
				displayStr := fmt.Sprintf("%s: %s (%sm)", t.Type, t.Time, t.Height)
				if t.Type == "PM" && t.Coeff != "---" && t.Coeff != "" {
					displayStr += fmt.Sprintf(" C:%s", t.Coeff)
				}
				fmt.Printf("│ %-*s ", colWidth-2, displayStr)
			} else {
				fmt.Printf("│ %-*s ", colWidth-2, "")
			}
		}
		fmt.Println("│")
	}
	fmt.Println(strings.Repeat("=", tableWidth))
}

func cleanDateTitle(raw string) string {
	parts := strings.Fields(raw)
	var cleanParts []string
	for _, p := range parts {
		if !strings.Contains(p, "chevron") && p != "" {
			cleanParts = append(cleanParts, p)
		}
	}
	return strings.Join(cleanParts, " ")
}

func shortenDate(fullDate string) string {
	parts := strings.Split(fullDate, " ")
	if len(parts) >= 3 {
		j := parts[0]
		num := parts[1]
		m := parts[2]
		if len(j) > 4 {
			j = j[:4] + "."
		}
		if len(m) > 4 {
			m = m[:4] + "."
		}
		return fmt.Sprintf("%s %s %s", j, num, m)
	}
	return fullDate
}
