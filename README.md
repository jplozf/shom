# 🌊 Shom (Scraper des Horaires de Marées)

Un utilitaire en ligne de commande écrit en **Go** permettant de récupérer et d'afficher les **prévisions des marées** pour les ports français (comme Pénerf, Brest, etc.) directement dans le terminal. 

Les données sont présentées sous forme de tableau horizontal adaptatif allant de 1 à 7 jours.

---

## 🛠️ Fonctionnement technique & Prérequis

Le site officiel du SHOM étant une application dynamique (Single Page Application), le code HTML brut ne contient aucune donnée au téléchargement.

Pour contourner cela, ce programme utilise la bibliothèque **`chromedp`** pour piloter un navigateur Chrome/Chromium en arrière-plan (*headless*). Le script attend que le moteur JavaScript du SHOM ait entièrement généré le tableau des marées avant d'en extraire les données avec **`goquery`**.

### Prérequis système
*   **Go** (version 1.18 ou supérieure)
*   **Google Chrome** ou **Chromium** installé sur la machine exécutant le programme (utilisé automatiquement par `chromedp`).

### License
This project is licensed under the terms of the [MIT license](https://www.mit.edu/~amini/LICENSE.md).

---

## 🚀 Installation

1. Clonez ou créez votre dossier de projet :
   ```Bash
   mkdir shom
   cd shom
   ```
2. Initialisez le module et installez les dépendances :
    ```Bash
    go mod init shom
    go get github.com/chromedp/chromedp
    go get github.com/PuerkitoBio/goquery
    ```

3. Compilez le programme (optionnel) :
    ```Bash
    go build -o shom main.go
    ```

## 📖 Utilisation

Le programme accepte le nom du port en argument libre (les accents et la casse sont gérés automatiquement). Par défaut, il affiche uniquement les marées du jour en cours.
Afficher les marées d'aujourd'hui
```Bash
./shom penerf
./shom "la trinite sur mer"
```

Afficher les prévisions sur plusieurs jours (de 1 à 7 jours)

Utilisez l'option -j ou -jours :
```Bash
./shom -j 3 penerf
./shom -jours 7 brest
```

Exemple de rendu dans le terminal (`-j 3 penerf`) :
```Plaintext
================================================================C
│ PREVISIONS POUR LE PORT DE : PENERF                          │
=================================================================
│            │ Dim. 5 juil.   │ Lun. 6 juil.   │ Mar. 7 juil.   │
-----------------------------------------------------------------
│ Marée n°1  │ BM: 03:02      │ BM: 03:49      │ PM: 04:36 (63) │
│ Marée n°2  │ PM: 08:44 (67) │ PM: 09:31 (65) │ BM: 10:19      │
│ Marée n°3  │ BM: 15:15      │ BM: 16:00      │ PM: 17:51 (61) │
│ Marée n°4  │ PM: 21:08 (66) │ PM: 21:58 (64) │ BM: 23:38      │
=================================================================
Note : Les coefficients sont indiqués entre parenthèses à côté des Pleines Mers (PM).
```

## ⚠️ Avertissement légal / Disclaimer

Ce programme est un outil de développement personnel à but informatif. Il n'est pas affilié, associé, autorisé ou officiellement lié au Service Hydrographique et Océanographique de la Marine (SHOM) ni à aucune de ses filiales ou de ses partenaires.

Le site officiel du SHOM est accessible à l'adresse [https://maree.shom.fr](https://maree.shom.fr).

L'extraction de données (web scraping) dépendant exclusivement de la structure de l'interface du site tiers, ce script est susceptible de cesser de fonctionner ou de nécessiter des ajustements si le SHOM modifie la structure HTML de ses pages. Pour toute utilisation critique ou professionnelle, privilégiez les API ou les publications officielles du SHOM.