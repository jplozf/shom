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
	Type  string
	Time  string
	Coeff string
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
	// 1. Définition des flags de la ligne de commande
	daysFlag := flag.Int("jours", 1, "Nombre de jours à afficher (entre 1 et 7)")
	// On ajoute un alias court "-j" pour aller plus vite à la frappe
	flag.IntVar(daysFlag, "j", 1, "Nombre de jours à afficher (entre 1 et 7) [alias]")

	flag.Parse()

	// Les arguments restants (hors flags) constituent le nom du port
	portArgs := flag.Args()
	if len(portArgs) < 1 {
		fmt.Println("Erreur : Vous devez spécifier le nom d'un port.")
		fmt.Println("Usage : shom [-j nombre_de_jours] <nom_du_port>")
		fmt.Println("Exemples :")
		fmt.Println("  shom penerf              (Affiche aujourd'hui)")
		fmt.Println("  shom -j 4 penerf         (Affiche les 4 prochains jours)")
		os.Exit(1)
	}

	// Validation du nombre de jours
	daysToDisplay := *daysFlag
	if daysToDisplay < 1 || daysToDisplay > 7 {
		fmt.Fprintln(os.Stderr, "Erreur : Le nombre de jours doit être compris entre 1 et 7.")
		os.Exit(1)
	}

	rawPortName := strings.Join(portArgs, " ")
	portSlug := cleanPortName(rawPortName)
	url := fmt.Sprintf("https://maree.shom.fr/harbor/%s", portSlug)

	// 2. Initialisation de Chromedp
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
			fmt.Fprintf(os.Stderr, "Erreur : Temps d'attente dépassé (Timeout). Le port '%s' est peut-être invalide.\n", rawPortName)
			os.Exit(1)
		}
	}

	doc, err := goquery.NewDocumentFromReader(strings.NewReader(htmlContent))
	if err != nil {
		log.Fatalf("Erreur de parsing : %v", err)
	}

	var weeklyData []DayTides

	// 3. Extraction des données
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
					Type:  strings.TrimSpace(cells.Eq(0).Text()),
					Time:  strings.TrimSpace(cells.Eq(1).Text()),
					Coeff: strings.TrimSpace(cells.Eq(3).Text()),
				})
			}
		})

		if len(day.Tides) > 0 {
			weeklyData = append(weeklyData, day)
		}
	})

	// C'est ici qu'on applique la limite dynamique demandée par l'utilisateur !
	if len(weeklyData) > daysToDisplay {
		weeklyData = weeklyData[:daysToDisplay]
	}

	if len(weeklyData) == 0 {
		fmt.Println("Aucune donnée de marée trouvée sur la page.")
		return
	}

	// 4. Calcul de la largeur dynamique du tableau pour l'affichage
	// 12 caractères pour la colonne de gauche + 17 caractères par jour affiché
	tableWidth := 12 + (len(weeklyData) * 17) + 1

	headerText := fmt.Sprintf("PREVISIONS POUR LE PORT DE : %s", strings.ToUpper(rawPortName))

	fmt.Println("\n" + strings.Repeat("=", tableWidth))
	// On ajuste le centrage du titre à la largeur dynamique
	fmt.Printf("│ %-*s │\n", tableWidth-4, headerText)
	fmt.Println(strings.Repeat("=", tableWidth))

	// Ligne des dates
	fmt.Print("│            ")
	for _, day := range weeklyData {
		fmt.Printf("│ %-14s ", shortenDate(day.Date))
	}
	fmt.Println("│")
	fmt.Println(strings.Repeat("-", tableWidth))

	maxRows := 0
	for _, day := range weeklyData {
		if len(day.Tides) > maxRows {
			maxRows = len(day.Tides)
		}
	}

	// Lignes des marées
	for row := 0; row < maxRows; row++ {
		fmt.Printf("│ Marée n°%d  ", row+1)
		for _, day := range weeklyData {
			if row < len(day.Tides) {
				t := day.Tides[row]
				displayStr := fmt.Sprintf("%s: %s", t.Type, t.Time)
				if t.Type == "PM" && t.Coeff != "---" && t.Coeff != "" {
					displayStr += fmt.Sprintf(" (%s)", t.Coeff)
				}
				fmt.Printf("│ %-14s ", displayStr)
			} else {
				fmt.Print("│                ")
			}
		}
		fmt.Println("│")
	}
	fmt.Println(strings.Repeat("=", tableWidth))
	fmt.Println("Note : Les coefficients sont indiqués entre parenthèses à côté des Pleines Mers (PM).")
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
