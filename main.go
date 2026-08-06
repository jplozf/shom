package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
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
	GitShortHash   = "dev"
	GitRepoURL     = "https://github.com/jplozf/shom"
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

type Harbor struct {
	ID   string `json:"id"`
	Name string `json:"name"`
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

func getHarborsFilePath() string {
	cacheDir := getCacheDir()
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		log.Printf("⚠️ Impossible de créer le dossier de cache %s: %v", cacheDir, err)
		return filepath.Join(".", "harbors.json")
	}
	return filepath.Join(cacheDir, "harbors.json")
}

func loadHarborsIndex() ([]Harbor, error) {
	harborsPath := getHarborsFilePath()
	file, err := os.ReadFile(harborsPath)
	if err != nil {
		return nil, err
	}

	var harbors []Harbor
	if err := json.Unmarshal(file, &harbors); err != nil {
		return nil, err
	}
	return harbors, nil
}

func saveHarborsIndex(harbors []Harbor) error {
	harborsPath := getHarborsFilePath()
	jsonData, err := json.MarshalIndent(harbors, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(harborsPath, jsonData, 0644)
}

func upsertHarborInIndex(portSlug, harborName string) {
	id := strings.TrimSpace(strings.ToUpper(portSlug))
	if id == "" {
		return
	}

	name := strings.TrimSpace(harborName)
	if name == "" {
		name = id
	}

	harbors, _ := loadHarborsIndex()
	byID := make(map[string]Harbor, len(harbors)+1)

	for _, h := range harbors {
		hid := strings.TrimSpace(strings.ToUpper(h.ID))
		if hid == "" {
			continue
		}
		hName := strings.TrimSpace(h.Name)
		if hName == "" {
			hName = hid
		}
		byID[hid] = Harbor{ID: hid, Name: hName}
	}

	if existing, exists := byID[id]; !exists {
		byID[id] = Harbor{ID: id, Name: name}
	} else if strings.TrimSpace(existing.Name) == "" || existing.Name == existing.ID {
		existing.Name = name
		byID[id] = existing
	}

	orderedIDs := make([]string, 0, len(byID))
	for harborID := range byID {
		orderedIDs = append(orderedIDs, harborID)
	}
	sort.Strings(orderedIDs)

	updatedHarbors := make([]Harbor, 0, len(orderedIDs))
	for _, harborID := range orderedIDs {
		updatedHarbors = append(updatedHarbors, byID[harborID])
	}

	if err := saveHarborsIndex(updatedHarbors); err != nil {
		log.Printf("⚠️ Impossible de mettre à jour le fichier harbors.json: %v", err)
	}
}

func syncHarborsIndexWithCache() {
	cacheDir := getCacheDir()
	files, err := os.ReadDir(cacheDir)
	if err != nil {
		return
	}

	existingHarbors, _ := loadHarborsIndex()
	nameByID := make(map[string]string, len(existingHarbors))
	for _, h := range existingHarbors {
		hid := strings.TrimSpace(strings.ToUpper(h.ID))
		if hid == "" {
			continue
		}
		hName := strings.TrimSpace(h.Name)
		if hName == "" {
			hName = hid
		}
		nameByID[hid] = hName
	}

	seen := make(map[string]struct{})
	var ids []string
	for _, f := range files {
		if f.IsDir() || filepath.Ext(f.Name()) != ".json" {
			continue
		}
		if f.Name() == "harbors.json" {
			continue
		}
		id := strings.TrimSpace(strings.ToUpper(strings.TrimSuffix(f.Name(), ".json")))
		if id == "" {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}

	sort.Strings(ids)

	harbors := make([]Harbor, 0, len(ids))
	for _, id := range ids {
		name := nameByID[id]
		if strings.TrimSpace(name) == "" {
			name = id
		}
		harbors = append(harbors, Harbor{ID: id, Name: name})
	}

	if err := saveHarborsIndex(harbors); err != nil {
		log.Printf("⚠️ Impossible de synchroniser le fichier harbors.json: %v", err)
	}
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
			if f.Name() == "harbors.json" {
				continue
			}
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

	// Synchronise l'index des ports avec les fichiers de cache réellement présents.
	syncHarborsIndexWithCache()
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
			if f.Name() == "harbors.json" {
				continue
			}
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

	// Reconstruit l'index des ports à partir du cache réellement présent.
	syncHarborsIndexWithCache()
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

	textMode := flag.Bool("t", false, "Affichage brut au format texte pour parsing (awk)")
	flag.Parse()

	if *versionFlag {
		fmt.Printf("🌊 Shom version %s.%s-%s - %s\n", VersionM, GitCommitCount, GitShortHash, GitRepoURL)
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
		fmt.Println("Erreur  : Vous devez spécifier le nom d'un port.")
		fmt.Println("Usage   : shom [-j jours | -t] <nom_du_port>  OU  shom [-v | -l | -p | -r]")
		fmt.Println("Options :")
		fmt.Println("     -j : Nombre de jours à afficher (entre 1 et 7, par défaut 1)")
		fmt.Println("     -t : Affichage brut au format texte pour parsing (awk)")
		fmt.Println("     -v : Affiche la version du programme")
		fmt.Println("     -l : Liste les ports en cache local et leur validité")
		fmt.Println("     -p : Supprime les fichiers de cache obsolètes")
		fmt.Println("     -r : Force la mise à jour internet de tous les fichiers du cache")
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
		// --- CORRECTION CACHE ---
		// Au lieu de regarder os.Stat ModTime, on regarde si le cache contient la date d'aujourd'hui
		// en appelant temporairement filterPastDays
		validData := filterPastDays(cachedData)

		// Si après filtrage il nous reste assez de jours pour l'affichage, le cache est parfait !
		if len(validData) >= daysToDisplay {
			weeklyData = cachedData
			loadedFromCache = true
		}
	}

	if !loadedFromCache {
		if !*textMode {
			fmt.Printf("🌐 [Online] Connexion au SHOM pour le port de : %s...\n", strings.ToUpper(rawPortName))
		}
		onlineData, err := fetchOnlineData(portSlug)

		if err != nil {
			// Gestion des modes dégradés / déconnexion
			if len(cachedData) > 0 {
				if !*textMode {
					fmt.Fprintln(os.Stderr, "📶 Problème de connexion. Utilisation du cache local disponible.")
				}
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
		if !*textMode {
			fmt.Printf("💾 [Cache] Données chargées depuis le cache local pour %s\n", strings.ToUpper(rawPortName))
		}
	}

	if len(weeklyData) == 0 {
		fmt.Println("Aucune donnée de marée disponible.")
		return
	}

	// Enregistre le port demandé dans ~/.shom/harbors.json.
	upsertHarborInIndex(portSlug, rawPortName)

	// 1. On supprime les jours passés
	weeklyData = filterPastDays(weeklyData)

	// 2. Maintenant qu'on démarre à la bonne date, on limite à l'affichage demandé (ex: 3 jours : 9, 10, 11)
	if len(weeklyData) > daysToDisplay {
		weeklyData = weeklyData[:daysToDisplay]
	}

	// --- GESTION DU MODE TEXTE BRUT (-t) ---
	if *textMode {
		if len(weeklyData) == 0 || len(weeklyData[0].Tides) == 0 {
			fmt.Printf("%s,pas de données\n", strings.ToUpper(rawPortName))
			return
		}

		dayToday := weeklyData[0]
		var parts []string

		parts = append(parts, strings.ToUpper(rawPortName))

		// On boucle sur les marées du jour (uniquement la colonne 0 / Aujourd'hui)
		for _, t := range dayToday.Tides {
			// On reconstruit exactement la chaîne demandée
			displayStr := fmt.Sprintf("%s: %s (%sm)", t.Type, t.Time, t.Height)
			if t.Type == "PM" && t.Coeff != "---" && t.Coeff != "" {
				displayStr += fmt.Sprintf(" C:%s", t.Coeff)
			}
			parts = append(parts, displayStr)
		}

		// On joint le tout avec des virgules et on l'affiche sur la sortie standard
		fmt.Println(strings.Join(parts, ","))
		return // On s'arrête ici pour ne pas dessiner le tableau
	}

	colWidth := 25                                                            // Augmenté légèrement pour accueillir l'indicateur sans tronquer
	tableWidth := 14 + (len(weeklyData)*colWidth + 1) + (len(weeklyData) - 1) // Largeur totale du tableau
	headerText := fmt.Sprintf("%s", strings.ToUpper(rawPortName))

	fmt.Println("\n" + strings.Repeat("=", tableWidth))
	fmt.Printf("│ %-*s │\n", tableWidth-4, headerText)
	fmt.Println(strings.Repeat("=", tableWidth))

	// Affichage des dates des colonnes
	fmt.Print("│            ")
	for _, day := range weeklyData {
		fmt.Printf("│ %-*s ", colWidth-2, shortenDate(day.Date))
	}
	fmt.Println("│")
	fmt.Println(strings.Repeat("-", tableWidth))

	// 1. Détermination précise de la ligne où afficher le curseur "►"
	now := time.Now()
	nowMinutes := now.Hour()*60 + now.Minute()

	// On va associer l'heure actuelle à une ligne physique du tableau
	// Le tableau aura la structure suivante pour un jour à N marées :
	// Ligne 0 : Spacer avant N°1
	// Ligne 1 : Marée N°1
	// Ligne 2 : Spacer entre N°1 et N°2
	// Ligne 3 : Marée N°2
	// ...
	// Ligne (2N-1) : Marée N°S
	// Ligne (2N)   : Spacer après la dernière marée

	targetArrowRow := -1
	if len(weeklyData) > 0 && len(weeklyData[0].Tides) > 0 {
		dayToday := weeklyData[0]

		// Par défaut, si on est après tout le monde, ce sera le tout dernier spacer
		targetArrowRow = (len(dayToday.Tides) * 2)

		for i, t := range dayToday.Tides {
			var th, tm int
			_, _ = fmt.Sscanf(t.Time, "%d:%d", &th, &tm)
			tideMinutes := th*60 + tm

			// Fenêtre de ±15 minutes autour de la marée physique
			if nowMinutes >= tideMinutes-15 && nowMinutes <= tideMinutes+15 {
				targetArrowRow = (i * 2) + 1 // Cible la ligne de texte de la marée
				break
			}

			// Si on est avant cette marée (et hors fenêtre de la marée précédente),
			// le curseur se place sur le spacer qui précède cette marée.
			if nowMinutes < tideMinutes-15 {
				targetArrowRow = i * 2 // Cible le spacer précédent
				break
			}
		}
	}

	// 2. Calcul de la hauteur de la grille (Spacers haut/bas inclus)
	maxTides := 0
	for _, day := range weeklyData {
		if len(day.Tides) > maxTides {
			maxTides = len(day.Tides)
		}
	}
	// Hauteur totale : (maxTides * 2) + 1 lignes
	maxGridRows := (maxTides * 2) + 1

	// 3. Rendu de la grille alternée ligne par ligne
	for row := 0; row < maxGridRows; row++ {
		// La ligne 0 est un spacer, la ligne 1 est une marée, la ligne 2 un spacer, etc.
		isSpacerRow := row%2 == 0
		tideIdx := (row - 1) / 2

		// Vérification si cette ligne doit porter la flèche indicatrice
		isArrowLine := (row == targetArrowRow)

		// Rendu de la colonne d'en-tête gauche vide
		if !isSpacerRow {
			fmt.Printf("│ Marée N°%d  ", tideIdx+1)
		} else {
			fmt.Printf("│ %-*s ", 10, "")
		}

		// --- COLONNE 1 (Aujourd'hui) ---
		if len(weeklyData) > 0 {
			day := weeklyData[0]

			// C'est ICI (le trait vertical entre Aujourd'hui et J+1) qu'on place le curseur
			if isArrowLine {
				fmt.Printf("►")
			} else {
				fmt.Printf("│")
			}

			if isSpacerRow {
				fmt.Printf(" %-*s ", colWidth-2, "")
			} else if tideIdx < len(day.Tides) {
				t := day.Tides[tideIdx]
				displayStr := fmt.Sprintf("%s:%s (%sm)", t.Type, t.Time, t.Height)
				if t.Type == "PM" && t.Coeff != "---" && t.Coeff != "" {
					displayStr += fmt.Sprintf(" C:%s", t.Coeff)
				}
				fmt.Printf(" %-*s ", colWidth-2, displayStr)
			} else {
				fmt.Printf(" %-*s ", colWidth-2, "")
			}

			fmt.Printf("│")
		}

		// --- COLONNES SUIVANTES (J+1, J+2...) ---
		for colIdx := 1; colIdx < len(weeklyData); colIdx++ {
			day := weeklyData[colIdx]

			if isSpacerRow {
				fmt.Printf(" %-*s │", colWidth-2, "")
			} else if tideIdx < len(day.Tides) {
				t := day.Tides[tideIdx]
				displayStr := fmt.Sprintf("%s:%s (%sm)", t.Type, t.Time, t.Height)
				if t.Type == "PM" && t.Coeff != "---" && t.Coeff != "" {
					displayStr += fmt.Sprintf(" C:%s", t.Coeff)
				}
				fmt.Printf(" %-*s │", colWidth-2, displayStr)
			} else {
				fmt.Printf(" %-*s │", colWidth-2, "")
			}
		}
		fmt.Println()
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

func filterPastDays(data []DayTides) []DayTides {
	if len(data) == 0 {
		return data
	}
	now := time.Now()
	currentDay := fmt.Sprintf("%d", now.Day())
	startIndex := 0
	for i, day := range data {
		parts := strings.Fields(day.Date)
		if len(parts) >= 2 {
			dayNum := strings.TrimLeft(parts[1], "0")
			if dayNum == currentDay {
				startIndex = i
				break
			}
		}
	}
	if startIndex > 0 && startIndex < len(data) {
		return data[startIndex:]
	}

	return data
}
