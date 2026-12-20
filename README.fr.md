<p align="center">
  <picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/vyos-sflow-logo-dark.png"><img src="docs/images/vyos-sflow-logo.png" alt="logo vyos-sflow" width="420"></picture>
</p>

[English](README.md) · [简体中文](README.zh.md) · [हिन्दी](README.hi.md) · [Español](README.es.md) · [العربية](README.ar.md) · **Français** · [বাংলা](README.bn.md) · [Português](README.pt.md) · [Русский](README.ru.md) · [Bahasa Indonesia](README.id.md) · [اردو](README.ur.md) · [Deutsch](README.de.md) · [日本語](README.ja.md) · [Tiếng Việt](README.vi.md) · [한국어](README.ko.md) · [繁體中文](README.zh-TW.md)

# vyos-sflow
<img width="1280" height="720" alt="vyos-sflow : télécharger, lancer et ouvrir le tableau de bord" src="docs/images/vyos-sflow-quickstart.gif" />

Analyse locale du trafic sFlow pour VyOS et Linux. Consultez la bande passante, les principaux émetteurs et les enregistrements de flux récents dans votre navigateur ou par SSH.

**▶ [Essayez la démo en ligne (lecture seule, trafic simulé)](https://githubflyideas.github.io/vyos-sflow/demo/)**

[Démarrage rapide](#démarrage-rapide) · [Plus de réglages](#plus-de-réglages) · [Vue terminal](#vue-terminal-temporaire-tui) · [Captures d'écran](#captures-décran) · [Manuel d'utilisation](docs/MANUAL.md) · [Installation en service](docs/VYOS.md)

[Buy Me a Coffee](https://www.buymeacoffee.com/route66traffic66) — si vyos-sflow vous est utile, vous pouvez soutenir le projet ici.

| Fonction | Détails |
| --- | --- |
| Web | Bande passante, trafic des interfaces d'après les compteurs propres de l'appareil, classements des clients/serveurs et enregistrements de flux ; cinq thèmes, du clair au sombre |
| TUI | Une commande pour une vue temporaire par SSH |
| History | Enregistrements de flux pendant 2 jours (48 heures) ; moins quand le disque vient à manquer. Classements par hôte, application, protocole pour chacun des jours d'il y a 2 à 7 jours quand vous définissez `retention-days`, et totaux horaires par service de port pendant 120 jours. Les résumés qui les sous-tendent sont de taille limitée, donc la base de données ne peut pas remplir le disque. Stocké avec DuckDB™ |
| Texte de l'interface | 15 langues d'interface |
| Compilation | Linux amd64, y compris VyOS |

## Démarrage rapide

Vous débutez ici ? Ces trois étapes sont tout ce qu'il vous faut. Tout le reste de cette page est optionnel et se trouve sous la ligne.

### 1. Activer l'échantillonnage du trafic

Connectez-vous au routeur par SSH. Remplacez `eth0` par l'interface que vous voulez surveiller et `ROUTER_IP` par l'adresse IPv4 de cette interface. Trouvez-la avec `ip -4 addr show dev eth0`. Sautez cette étape si sFlow envoie déjà vers `127.0.0.1:6343`.

```sh
configure
set system sflow interface eth0
set system sflow agent-address ROUTER_IP
set system sflow sampling-rate 1000
set system sflow polling 30
set system sflow server 127.0.0.1 port 6343
commit
save
exit
```

### 2. Télécharger et lancer

Dans un répertoire accessible en écriture sur le routeur :

```sh
curl -fLO https://github.com/githubflyideas/vyos-sflow/releases/download/v1.5.18/vyos-sflow-1.5.18-linux-amd64.tar.gz &&
curl -fLO https://github.com/githubflyideas/vyos-sflow/releases/download/v1.5.18/SHA256SUMS &&
sha256sum --ignore-missing -c SHA256SUMS &&
tar -xzf vyos-sflow-1.5.18-linux-amd64.tar.gz &&
cd vyos-sflow-1.5.18-linux-amd64 &&
./vyos-sflow serve
```

À l'invite d'adresse Web, les adresses LAN de ce routeur sont listées en premier : tapez le numéro de l'une d'elles pour ouvrir le tableau de bord depuis votre réseau. Appuyez sur **Enter** pour le garder sur cette machine uniquement (`127.0.0.1`) ; choisissez `0.0.0.0` seulement si vous voulez vraiment toutes les interfaces. Sans terminal (scripts, tubes), il n'y a pas d'invite et l'interface Web reste sur `127.0.0.1`.

Au démarrage, deux questions sont posées : c'était l'adresse Web. La deuxième concerne l'adresse sFlow — appuyez simplement sur **Enter**, car le sFlow de ce routeur va vers `127.0.0.1`. N'y choisissez l'IP LAN que si un autre appareil envoie du sFlow à cette machine.

Vous voulez que la page History classe chaque jour d'il y a 2 à 7 jours ? Lancez `./vyos-sflow serve -retention-days 7` au lieu de `./vyos-sflow serve` (n'importe quelle valeur de 3 à 7 ; voir [Jours de l'historique](#combien-de-jours-la-page-history-classe)).

### 3. Ouvrir le tableau de bord

Ouvrez **`http://ROUTER_IP:8066`** dans votre navigateur, avec l'adresse IP que vous avez tapée. Si la page ne s'ouvre pas, vérifiez le pare-feu VyOS : autorisez TCP 8066 (Web) et UDP 6343 (sFlow) vers le routeur lui-même. Si vous avez gardé `127.0.0.1`, ouvrez d'abord un tunnel SSH sur votre ordinateur avec `ssh -N -L 8066:127.0.0.1:8066 SSH_USER@ROUTER_IP`, puis ouvrez `http://127.0.0.1:8066`. Connectez-vous avec **`admin` / `tryvyossflow66`**, changez le mot de passe, puis ouvrez **Overview** ou **Top**. Les graphiques se remplissent à mesure que le trafic échantillonné arrive ; **Sources** aide à diagnostiquer un graphique vide.

C'est tout : vous avez maintenant des graphiques de trafic, les principaux clients et serveurs, et les enregistrements de flux. Gardez le terminal ouvert pendant l'exécution ; appuyez sur `Ctrl+C` pour arrêter.

---

## Plus de réglages

Pour quand vous voulez plus que le démarrage rapide : combien de temps l'historique est conservé, l'arrêt et le redémarrage, la sécurité et Docker.

### Arrêter et redémarrer, où vivent les données

**Arrêter et redémarrer :** gardez ce terminal ou cette session SSH ouvert pendant l'exécution. Appuyez sur `Ctrl+C` pour arrêter ; lancez `./vyos-sflow serve` depuis le même répertoire pour continuer. Les comptes et l'historique sont stockés dans `./vyso_sflow_data` — gardez ce dossier. (L'orthographe `vyso` est historique et conservée exprès pour que les données existantes soient retrouvées après une mise à niveau.)

> [!WARNING]
> L'interface Web (TCP `8066`) écoute sur `127.0.0.1` sauf si vous choisissez une adresse à l'invite ou avec `-addr`/`VYOS_SFLOW_ADDR`. sFlow en UDP `6343` écoute sur toutes les interfaces pour qu'un routeur sur un autre hôte puisse l'atteindre ; quand l'exportateur est ce routeur, utilisez `-listen 127.0.0.1:6343`, sinon limitez l'UDP avec votre pare-feu. sFlow est pris d'**un seul appareil** : la première adresse qui l'envoie (`127.0.0.1` pour ce routeur lui-même). Les datagrammes de toute autre adresse sont rejetés et comptés sur la page Sources. Pour passer à un autre appareil, utilisez **Accept another UDP source** sur la page Data cleanup. La place n'est jamais libérée d'elle-même : si la source acceptée reste silencieuse plus d'une heure pendant que d'autres sources sont refusées, les pages en avertissent au lieu de laisser la collecte morte en silence. Changez le mot de passe par défaut avant d'exposer l'interface Web où que ce soit. HTTP n'est pas chiffré ; [TLS est optionnel](docs/VYOS.md). Les versions jusqu'à 1.2.5 liaient l'interface Web à toutes les interfaces par défaut ; voir le [journal des modifications](CHANGELOG.md).

### Combien de jours la page History classe

Les enregistrements de flux sont toujours conservés 2 jours (48 heures). La page History peut aussi classer les hôtes, applications, protocoles pour chacun des jours d'il y a 2 à 7 jours ; définissez `retention-days` sur le nombre de jours en arrière que vous voulez, de 3 à 7. La valeur par défaut est 2, ce qui n'affiche aucun onglet de jour. Le nombre est l'onglet le plus ancien : 5 donne les jours d'il y a 2, 3, 4 et 5 jours. Les totaux horaires qui les sous-tendent sont petits : quelques lignes par hôte, application, protocole chaque heure, pas une par flux. Aujourd'hui et hier sont toujours classés par défaut.

**Exécution directe du binaire** (étape 2 ci-dessus), 7 jours en arrière :

```sh
./vyos-sflow serve -retention-days 7
```

**Installé en service** ([docs/VYOS.md](docs/VYOS.md)) : dans `/config/vyos-sflow/service.env`, changez `VYOS_SFLOW_RETENTION_DAYS=2` en `VYOS_SFLOW_RETENTION_DAYS=7` (ajoutez la ligne si votre fichier ne l'a pas), puis lancez `sudo systemctl restart vyos-sflow.service`.

**Docker :** ajoutez `-e VYOS_SFLOW_RETENTION_DAYS=7`, comme dans la deuxième commande sous [Lancer avec Docker](#lancer-avec-docker).

Augmenter le nombre plus tard conserve tout. Le diminuer supprime les classements plus anciens que le nouveau nombre, donc cela demande `-accept-48h-retention` (ou `VYOS_SFLOW_ACCEPT_48H_RETENTION=true`) une fois ; sauvegardez d'abord le répertoire de données.

### Lancer avec Docker

L'image de conteneur officielle est publiée sur le GitHub Container Registry. Elle exécute le même binaire statique Linux amd64, avec les comptes et l'historique conservés dans un volume nommé pour qu'ils survivent au remplacement du conteneur.

**2 jours de détail des flux (48 heures), par défaut :**

```sh
# HOST_IP: an address of this host (its LAN address; 127.0.0.1 keeps a port to this machine only).
# Never publish these ports on a public address.
docker run -d --name vyos-sflow \
  -p HOST_IP:8066:8066 -p HOST_IP:6343:6343/udp \
  -v vyos-sflow-data:/data \
  -e VYOS_SFLOW_PASSWORD='choose-a-password' \
  ghcr.io/githubflyideas/vyos-sflow:latest
```

**Classements jour par jour sur la page History**, ici pour 7 jours en arrière. La seule différence est la ligne `VYOS_SFLOW_RETENTION_DAYS=7` (n'importe quelle valeur de 3 à 7) ; les enregistrements de flux restent à 48 heures :

```sh
# HOST_IP: an address of this host (its LAN address; 127.0.0.1 keeps a port to this machine only).
# Never publish these ports on a public address.
docker run -d --name vyos-sflow \
  -p HOST_IP:8066:8066 -p HOST_IP:6343:6343/udp \
  -v vyos-sflow-data:/data \
  -e VYOS_SFLOW_PASSWORD='choose-a-password' \
  -e VYOS_SFLOW_RETENTION_DAYS=7 \
  ghcr.io/githubflyideas/vyos-sflow:latest
```

Lancez l'une des deux. Seules les valeurs de 2 à 7 sont acceptées. Pour changer un conteneur existant, supprimez-le (`docker rm -f vyos-sflow`) et lancez l'autre commande avec le même volume : passer à plus de jours conserve tout ; passer à moins de jours demande aussi `-e VYOS_SFLOW_ACCEPT_48H_RETENTION=true`, car les classements horaires plus anciens que 2 jours sont alors supprimés définitivement (sauvegardez d'abord le volume).

Ouvrez `http://HOST_IP:8066` et connectez-vous comme `admin` avec le mot de passe que vous avez défini. Le mot de passe demande au moins 12 caractères et ne s'applique qu'à un volume neuf ; un volume existant garde ses comptes. Pointez le sFlow de votre routeur vers l'UDP 6343 sur l'hôte ; le premier appareil qui envoie est le seul accepté. La base de données est intégrée au volume de données, donc il n'y a pas de serveur de base de données séparé à installer ou à lancer. Épinglez une version au lieu de `latest` si vous préférez, par exemple `ghcr.io/githubflyideas/vyos-sflow:1.5.18`.

### Vue terminal temporaire (TUI)

Pour un coup d'œil rapide par SSH, lancez une commande :

```sh
./vyos-sflow tui
```

- **Aucun service local en cours :** démarre un collecteur sFlow temporaire et ouvre le tableau de bord en terminal. Aucune commande `serve` séparée, aucun navigateur ni installation de service n'est nécessaire.
- **Service local déjà en cours :** s'y connecte avec ses identifiants locaux au lieu de démarrer un second collecteur. Un service compte comme en cours quand le répertoire de données (`./vyso_sflow_data`, ou `VYOS_SFLOW_DATA`) contient l'adresse que le service a écrite au démarrage et que cette adresse répond, ou quand quelque chose écoute sur `127.0.0.1:8066`. `-data`, `-url` se connectent toujours à un service existant.
- **Quitter avec `q` ou `Ctrl+C` :** ferme la TUI et tout collecteur temporaire qu'elle a démarré. Un service existant continue de tourner.

L'historique de la TUI autonome ne dure que le temps de cette session. Ses données temporaires sont supprimées à la sortie ; les comptes existants et `./vyso_sflow_data` ne sont pas effacés. Continuez d'utiliser `serve` ou le service système optionnel quand vous voulez une collecte continue et un historique persistant.

Appuyez sur `?` pour l'aide clavier. La vue terminal tourne sur le routeur lui-même, par SSH, et s'attache au service qui s'y trouve avec le jeton propre du service ; `-data DIR` nomme le répertoire de données du service quand ce n'est pas celui par défaut. Depuis une autre machine, utilisez la page Web. Les options de connexion explicites ne démarrent jamais un collecteur de remplacement si la connexion échoue.

### API pour les scripts

Tout ce que les pages montrent est aussi une API JSON sous `/api/v1` (l'ancienne orthographe `/api` de chaque route fonctionne toujours). Aucun réglage ne l'active : au premier démarrage, le service écrit deux jetons API dans le répertoire de données, `api-token` (lecture-écriture) et `api-token-readonly` (lecture seule, à remettre à un système de surveillance). Envoyez-en un comme jeton bearer :

```sh
curl -H "Authorization: Bearer $(cat ./vyso_sflow_data/api-token-readonly)" \
  http://127.0.0.1:8066/api/v1/status
```

Le jeton en lecture seule ne peut que lire ; les appels d'administrateur lui restent fermés. La description complète est servie à `/api/v1/openapi.json` et conservée dans [docs/openapi.json](docs/openapi.json) ; le [manuel](docs/MANUAL.md) a les détails.

## Lire les chiffres

| Vue | Ce que les chiffres signifient |
| --- | --- |
| Overview | Les indicateurs principaux couvrent tout le trafic dans la plage sélectionnée. Les minutes sans données enregistrées sont laissées comme des trous dans le graphique, pas dessinées comme zéro, et les totaux sur une période contenant de telles minutes sont marqués *partial data*. Les directions entrante/sortante des graphiques sont relatives à l'exportateur et à l'interface affichés, pas automatiquement à une liaison WAN. Le trafic des interfaces vient des compteurs d'interface propres de l'appareil (les mêmes valeurs que lit SNMP). |
| TOP | Les 33 principaux clients et les 33 principaux serveurs sont deux perspectives sur le même trafic. Les rôles sont déduits ; n'additionnez pas les deux listes. Le total de tout le trafic inclut aussi les entrées hors du classement. |
| Enregistrements de flux | Les enregistrements les plus récents d'abord, 100 par page, sur au plus 24 heures, même avec une sélection globale de 48 heures. La page montre la fenêtre effective. Le multiplicateur estimé est le taux d'échantillonnage effectif mesuré ; ce n'est pas le ratio d'échantillonnage configuré sur le routeur. |
| Diagnostics | La réconciliation des interfaces compare les compteurs propres de chaque interface avec ce que les échantillons totalisent ; une direction loin de 100 % n'est en général pas échantillonnée sur l'appareil. |

## Captures d'écran

Ces captures montrent l'application en fonctionnement, plutôt que des maquettes d'interface.

### Tableau de bord Web

Capture VyOS native de la v1.2.9 : le sFlow propre du routeur échantillonne de vrais téléchargements à 1 sur 1000, sur une ISO live rolling VyOS 2026.10.30 dans une VM. Rien n'est simulé ni retouché ; la VM perd certains paquets sFlow à la réception, ce que la page de diagnostics signale.

![Overview sur VyOS](docs/images/screenshots/vyos/web-overview.png)

<details>
<summary>Voir les classements clients/serveurs, les enregistrements de flux et la réconciliation des interfaces</summary>

**Classements des clients et des serveurs**

![Principaux émetteurs TOP sur VyOS](docs/images/screenshots/vyos/web-top.png)

**Enregistrements de flux récents**

![Enregistrements de flux sur VyOS](docs/images/screenshots/vyos/web-records.png)

**Réconciliation des interfaces**

![Diagnostics avec réconciliation des interfaces sur VyOS](docs/images/screenshots/vyos/web-sources.png)


</details>

### Interface terminal

Un vrai terminal Linux exécutant la v1.2.9 avec du sFlow synthétique envoyé au collecteur :

![Interface terminal montrant les principaux hôtes Top](docs/images/screenshots/v1.2.9/tui-top.png)

## Installation optionnelle

Vous voulez un démarrage automatique ? [Installez en service](docs/VYOS.md). Sinon, continuez d'exécuter le programme directement.

[Configuration](docs/VYOS.md) · [Manuel d'utilisation](docs/MANUAL.md) · [Compatibilité et validation](docs/VALIDATION.md) · [Sécurité et vérification d'un téléchargement](SECURITY.md)

## Feuille de route

- Réécriture en Rust — programmée.

## Licence et marques

vyos-sflow est sous licence **[Apache License 2.0](LICENSE)**. Conservez le fichier [NOTICE](NOTICE) avec les redistributions. vyos-sflow est dérivé de [Traffic66](https://github.com/githubflyideas/traffic66) par le même titulaire des droits ; les fichiers de licence hérités de Traffic66 dans les commits antérieurs ont été remplacés par Apache-2.0. [upstream-manifest.json](upstream-manifest.json) est un enregistrement historique de provenance des fichiers en amont au moment de la dérivation, y compris ces anciens fichiers de licence ; ses empreintes sont volontairement laissées inchangées.

La licence n'accorde pas de droits de marque. Les noms « vyos-sflow » et « Traffic66 » et le logo du projet sont réservés ; voir [TRADEMARKS.md](TRADEMARKS.md). Les licences et avis des tiers sont listés dans [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

**DuckDB est une marque de la DuckDB Foundation.** Ce projet utilise DuckDB comme base de données intégrée. Ce n'est pas un produit officiel DuckDB et il n'est ni affilié à la DuckDB Foundation, ni parrainé ni approuvé par elle. DuckDB est distribué sous licence MIT ; les licences logicielles n'accordent pas de droits sur les marques ou logos DuckDB.
