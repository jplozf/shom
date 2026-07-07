# 🌊 Shom (Scraper des Horaires de Marées)

Un utilitaire en ligne de commande écrit en **Go** permettant de récupérer et d'afficher les **prévisions des marées** pour les ports français (comme Pénerf, Brest, etc.) directement dans le terminal. 

Les données sont présentées sous forme de tableau horizontal adaptatif allant de 1 à 7 jours.

---

## 🛠️ Fonctionnement technique & Prérequis

Le site officiel du [SHOM](https://maree.shom.fr) étant une application dynamique (Single Page Application), le code HTML brut ne contient aucune donnée au téléchargement.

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

* Afficher les marées d'aujourd'hui :
```Bash
./shom penerf
./shom "la trinite-sur-mer"
```

* Afficher les prévisions sur plusieurs jours (de 1 à 7 jours), par défaut un seul jour est affiché, utilisez l'option `-j` ou `-jours` :
```Bash
./shom -j 3 penerf
./shom -jours 7 brest
```

Exemple de rendu dans le terminal (`-j 3 penerf`) :
```Plaintext
💾 [Cache] Données chargées depuis le cache local pour PENERF

============================================================================================
│ PENERF                                                                                   │
============================================================================================
│            │ Mard. 7 juil.           │ Merc. 8 juil.           │ Jeud. 9 juil.           │
--------------------------------------------------------------------------------------------
│            │                         │                         │                         │
│ Marée N°1  │ BM:04:18 (1.56m)        │ BM:05:09 (1.66m)        │ BM:06:08 (1.74m)        │
│            │                         │                         │                         │
│ Marée N°2  │ PM:10:04 (4.49m) C:59   │ PM:11:04 (4.40m) C:54   │ PM:12:25 (4.37m) C:52   │
│            ►                         │                         │                         │
│ Marée N°3  │ BM:16:43 (1.70m)        │ BM:17:38 (1.79m)        │ BM:18:41 (1.81m)        │
│            │                         │                         │                         │
│ Marée N°4  │ PM:22:37 (4.56m) C:56   │ PM:23:44 (4.45m) C:52   │ ---:--:-- (---m)        │
│            │                         │                         │                         │
============================================================================================
```
Notez le curseur `►` visible entre la 1ère et 2ème colonne, indiquant la situation actuelle en fonction de l'heure de la journée.

Les hauteurs d'eau sont affichées entre parenthèses, et le coefficient de marée est visible en fin de ligne de Pleine Mer (PM).

Les differentes options utilisables sur la ligne de commande sont les suivantes :
```Plaintext
    -j : Nombre de jours à afficher (entre 1 et 7, par défaut 1)
    -t : Affichage brut au format texte pour parsing (awk)
    -v : Affiche la version du programme
    -l : Liste les ports en cache local et leur validité
    -p : Supprime les fichiers de cache obsolètes
    -r : Force la mise à jour internet de tous les fichiers du cache
```

Lors de la requête des informations sur un port donné, les données du [SHOM](https://maree.shom.fr) sont stockées dans un cache local situé dans le dossier `~/.shom`. Cela évite d'avoir à requêter sur internet à chaque nouvelle demande. Les données sont alors lues depuis le cache si elles sont toujours valides.

* L'option `-l` permet de lister les différents ports enregistrés dans le cache ainsi que leurs dates de validité.
* L'option `-p` purge les fichiers de cache qui sont arrivés à expiration.
* L'option `-r` permet de rafraichir les données depuis le site du [SHOM](https://maree.shom.fr) pour tous les ports enregistrés dans le cache.

Enfin, l'option `-t`permet d'obtenir les résultats au format brut sur une seule ligne, uniquement pour la journée en cours, séparés par des virgules, ce qui peut être ensuite utile si l'on souhaite extraire ces données par `awk` ou en `CSV`.

Les données ont alors cette forme :
```Plaintext
PENERF,BM: 04:18 (1.56m),PM: 10:04 (4.49m) C:59,BM: 16:43 (1.70m),PM: 22:37 (4.56m) C:56
```


## ⚠️ Avertissement légal / Disclaimer

Ce programme est un outil de développement personnel à but informatif. Il n'est pas affilié, associé, autorisé ou officiellement lié au **Service Hydrographique et Océanographique de la Marine** (**SHOM**) ni à aucune de ses filiales ou de ses partenaires.

Le site officiel du **SHOM** est accessible à l'adresse [https://maree.shom.fr](https://maree.shom.fr).

L'extraction de données (web scraping) dépendant exclusivement de la structure de l'interface du site tiers, ce script est susceptible de cesser de fonctionner ou de nécessiter des ajustements si le [SHOM](https://maree.shom.fr) modifie la structure HTML de ses pages. Pour toute utilisation critique ou professionnelle, privilégiez les API ou les publications officielles du [SHOM](https://maree.shom.fr).