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

// Variables globales qui recevront les valeurs de Git via -ldflags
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
	out = strings.ReplaceAll(out, " ", "_")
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

// Récupère le chemin du fichier cache dans ~/.shom et crée le dossier s'il n'existe pas
func getCacheFilePath(portSlug string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		// Repli de secours dans le dossier courant en cas d'erreur rare sur le Home
		return filepath.Join(".", portSlug+".json")
	}

	cacheDir := filepath.Join(home, ".shom")

	// Crée le dossier ~/.shom s'il n'existe pas (droits standard 0755)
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

func main() {
	// Flags de ligne de commande
	versionFlag := flag.Bool("version", false, "Affiche la version du programme")
	flag.BoolVar(versionFlag, "v", false, "Affiche la version du programme [alias]")
	daysFlag := flag.Int("jours", 1, "Nombre de jours à afficher (entre 1 et 7)")
	flag.IntVar(daysFlag, "j", 1, "Nombre de jours à afficher (entre 1 et 7) [alias]")
	flag.Parse()

	// Si l'utilisateur demande la version, on l'affiche et on quitte
	if *versionFlag {
		fmt.Printf("shom version %s.%s-%s\n", VersionM, GitCommitCount, GitShortHash)
		os.Exit(0)
	}

	portArgs := flag.Args()
	if len(portArgs) < 1 {
		fmt.Println("Erreur : Vous devez spécifier le nom d'un port.")
		fmt.Println("Usage : shom [-j nombre_de_jours] <nom_du_port>")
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
		url := fmt.Sprintf("https://maree.shom.fr/harbor/%s", portSlug)

		ctx, cancel := chromedp.NewContext(context.Background())
		defer cancel()

		ctx, cancelTimeout := context.WithTimeout(ctx, 20*time.Second)
		defer cancelTimeout()

		var htmlContent string
		fmt.Printf("🌐 [Online] Connexion au SHOM pour le port : %s...\n", strings.ToUpper(rawPortName))

		portErrorChan := make(chan string, 1)

		chromedp.ListenTarget(ctx, func(ev interface{}) {
			if ev, ok := ev.(*network.EventResponseReceived); ok {
				if ev.Type == network.ResourceTypeDocument && ev.Response.URL == url {
					if ev.Response.Status == 404 {
						portErrorChan <- fmt.Sprintf("Erreur : Le port '%s' n'existe pas ou n'est pas reconnu par le SHOM.", rawPortName)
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
				fmt.Fprintln(os.Stderr, errMsg)
				if len(cachedData) > 0 {
					fmt.Fprintln(os.Stderr, "⚠️ Mode dégradé : Utilisation d'un ancien cache local disponible.")
					weeklyData = cachedData
				} else {
					os.Exit(1)
				}
			}
		case <-ctx.Done():
			if ctx.Err() == context.DeadlineExceeded {
				if len(cachedData) > 0 {
					fmt.Fprintln(os.Stderr, "📶 Hors connexion. Utilisation des données du cache local.")
					weeklyData = cachedData
				} else {
					fmt.Fprintf(os.Stderr, "Erreur : Pas de connexion internet et aucun cache local pour le port '%s'.\n", rawPortName)
					os.Exit(1)
				}
			}
		}

		if htmlContent != "" {
			doc, err := goquery.NewDocumentFromReader(strings.NewReader(htmlContent))
			if err != nil {
				log.Fatalf("Erreur de parsing : %v", err)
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
					weeklyData = append(weeklyData, day)
				}
			})

			if len(weeklyData) > 0 {
				saveCache(portSlug, weeklyData)
			}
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

	colWidth := 24
	tableWidth := 12 + (len(weeklyData) * colWidth) + (len(weeklyData)) + 2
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
