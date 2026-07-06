package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

type TideInfo struct {
	Type   string
	Time   string
	Height string
	Coeff  string
}

type DayTides struct {
	Date  string
	Tides []TideInfo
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

func main() {
	daysFlag := flag.Int("jours", 1, "Nombre de jours à afficher (entre 1 et 7)")
	flag.IntVar(daysFlag, "j", 1, "Nombre de jours à afficher (entre 1 et 7) [alias]")
	flag.Parse()

	portArgs := flag.Args()
	if len(portArgs) < 1 {
		fmt.Println("Erreur : Vous devez spécifier le nom d'un port.")
		fmt.Println("Usage : go run main.go [-j nombre_de_jours] <nom_du_port>")
		os.Exit(1)
	}

	daysToDisplay := *daysFlag
	if daysToDisplay < 1 || daysToDisplay > 7 {
		fmt.Fprintln(os.Stderr, "Erreur : Le nombre de jours doit être compris entre 1 et 7.")
		os.Exit(1)
	}

	rawPortName := strings.Join(portArgs, " ")
	portSlug := cleanPortName(rawPortName)
	url := fmt.Sprintf("https://maree.shom.fr/harbor/%s", portSlug)

	ctx, cancel := chromedp.NewContext(context.Background())
	defer cancel()

	ctx, cancelTimeout := context.WithTimeout(ctx, 25*time.Second)
	defer cancelTimeout()

	var htmlContent string
	fmt.Printf("Connexion au SHOM pour le port : %s...\n", strings.ToUpper(rawPortName))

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
			os.Exit(1)
		}
	case <-ctx.Done():
		if ctx.Err() == context.DeadlineExceeded {
			fmt.Fprintf(os.Stderr, "Erreur : Temps d'attente dépassé. Le port '%s' est peut-être invalide.\n", rawPortName)
			os.Exit(1)
		}
	}

	doc, err := goquery.NewDocumentFromReader(strings.NewReader(htmlContent))
	if err != nil {
		log.Fatalf("Erreur de parsing : %v", err)
	}

	var weeklyData []DayTides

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

	if len(weeklyData) > daysToDisplay {
		weeklyData = weeklyData[:daysToDisplay]
	}

	if len(weeklyData) == 0 {
		fmt.Println("Aucune donnée de marée trouvée.")
		return
	}

	// 4. Largeur adaptative (20 caractères de large par colonne pour intégrer l'heure + la hauteur)
	colWidth := 20
	tableWidth := 12 + (len(weeklyData) * colWidth) + 1

	headerText := fmt.Sprintf("PREVISIONS POUR LE PORT DE : %s", strings.ToUpper(rawPortName))

	fmt.Println("\n" + strings.Repeat("=", tableWidth))
	fmt.Printf("│ %-*s │\n", tableWidth-4, headerText)
	fmt.Println(strings.Repeat("=", tableWidth))

	// Ligne des dates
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

	// Lignes des marées (une seule ligne par marée)
	for row := 0; row < maxRows; row++ {
		fmt.Printf("│ Marée n°%d  ", row+1)
		for _, day := range weeklyData {
			if row < len(day.Tides) {
				t := day.Tides[row]

				// Format compact : "BM: 03:02 (1.31m)"
				displayStr := fmt.Sprintf("%s: %s (%sm)", t.Type, t.Time, t.Height)

				// Ajout du coefficient si c'est une Pleine Mer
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
