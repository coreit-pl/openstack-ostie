# ostie

[English](README.md) | **Polski**

Przełącznik kontekstów OpenStack w stylu [kubie](https://github.com/sbstp/kubie).

Zamiast `source projekt-openrc.sh` i wpisywania hasła przy każdym przełączeniu:

```console
$ ostie
OpenStack password for jan.kowalski: ********
(os:prod-waw) $ openstack server list
(os:prod-waw) $ ostie ctx            # TUI z listą kontekstów, bez pytania o hasło
(os:dev-krk) $ ostie exec 'prod-*' -- openstack quota show
(os:dev-krk) $ exit                  # koniec sesji — hasło znika razem z nią
```

> **Status:** wczesne wydanie (0.x). Wszystko, co tu opisano, działa, ale komendy, flagi
> i format wyjścia mogą się jeszcze zmienić przed wersją 1.0.0 — przy aktualizacji zajrzyj
> do [informacji o wydaniach](https://github.com/coreit-pl/openstack-ostie/releases).
> Pełna specyfikacja zachowania (po angielsku): [SPEC.md](SPEC.md).

## Jak to działa

- `ostie` otwiera **subshell** (zsh lub bash, zgodnie z `$SHELL`) z załadowanymi
  zmiennymi `OS_*` z wybranego pliku RC.
- O hasło pyta **raz na sesję** — zakładamy, że jest wspólne dla wszystkich
  środowisk. Hasło żyje tylko w środowisku sesji i nigdy nie jest zapisywane na dysk.
- W sesji `ostie ctx` przełącza kontekst: czyści wszystkie `OS_*` (poza hasłem)
  i ładuje nowe.
- Pliki RC są **parsowane, a nie wykonywane** — prośba Horizona o hasło (`read -sr`)
  jest pomijana, a plik nie może uruchomić żadnego kodu.

## Instalacja

### Wymagania

- Linux lub macOS,
- zsh lub bash,
- `openstack` CLI (lub inne narzędzia czytające zmienne `OS_*`),
- do budowania ze źródeł: Go 1.26+.

fzf **nie** jest wymagany — TUI jest wbudowane.

### Gotowe binarki (zalecane)

Pobierz archiwum dla swojej platformy (Linux/macOS, amd64/arm64) z
[GitHub Releases](https://github.com/coreit-pl/openstack-ostie/releases), zweryfikuj je
i zainstaluj binarkę:

```sh
VERSION=0.1.0            # wybierz najnowsze wydanie
OS=linux                 # lub darwin
ARCH=amd64               # lub arm64
BASE=https://github.com/coreit-pl/openstack-ostie/releases/download/v${VERSION}
curl -LO "${BASE}/ostie_${VERSION}_${OS}_${ARCH}.tar.gz"
curl -LO "${BASE}/checksums.txt"
sha256sum --check --ignore-missing checksums.txt   # macOS: shasum -a 256 --check --ignore-missing checksums.txt
tar -xzf "ostie_${VERSION}_${OS}_${ARCH}.tar.gz" ostie
install -m 0755 ostie ~/.local/bin/                # lub inny katalog z $PATH
```

### Ze źródeł

```sh
git clone https://github.com/coreit-pl/openstack-ostie.git
cd openstack-ostie
go build -o ostie ./cmd/ostie
install -m 0755 ostie ~/.local/bin/    # lub inny katalog z $PATH
```

### Przez `go install`

```sh
go install github.com/coreit-pl/openstack-ostie/cmd/ostie@latest
```

Binarka trafia do `$(go env GOPATH)/bin` (upewnij się, że jest w `$PATH`).

### Uzupełnianie poleceń (opcjonalnie)

zsh — w `~/.zshrc`:

```zsh
source <(ostie completion zsh)
```

bash — w `~/.bashrc`:

```bash
source <(ostie completion bash)
```

## Konfiguracja

### Pliki RC

Pobierz plik RC z Horizona (*Project → API Access → Download OpenStack RC File*)
i umieść go w `~/.config/openstack/`:

```
~/.config/openstack/
├── clouds.yaml          # ignorowany przez ostie
├── prod-waw.rc
├── dev-krk.rc
├── masked-openrc.sh     # nazwa prosto z Horizona też działa → kontekst "masked"
└── default.rc -> prod-waw.rc
```

- Nazwa kontekstu = nazwa pliku bez `.rc` lub `-openrc.sh`. Dozwolone znaki: litery,
  cyfry i `. _ @ + -` (nazwa musi zaczynać się literą lub cyfrą); pozostałe pliki są
  pomijane z ostrzeżeniem.
- Horizon nie umieszcza regionu w nazwie pliku — jeśli masz ten sam projekt
  w kilku regionach, nazwij pliki sam, np. `projekt-waw.rc`, `projekt-krk.rc`.
- Katalog można zmienić zmienną `OSTIE_DIR`.

### Kontekst domyślny

`default.rc` to kontekst używany przez `ostie` bez argumentów. Najwygodniej jako
symlink:

```sh
ln -sf prod-waw.rc ~/.config/openstack/default.rc
```

Bez `default.rc` każde uruchomienie `ostie` zaczyna się od wyboru kontekstu w TUI.

### Prompt

Domyślnie `ostie` dokleja do promptu prefiks `(os:<kontekst>)`. Wyłączenie:
`export OSTIE_NO_PROMPT=1`.

**Starship** — `ostie` nie rusza promptu zarządzanego przez starship. Dodaj do
`~/.config/starship.toml`:

```toml
[env_var.OSTIE_CONTEXT]
format = "[☁ $env_value]($style) "
style = "bold blue"
```

Moduł pokazuje się tylko w sesji ostie. (Wbudowany moduł `openstack` w starship
czyta `clouds.yaml`/`OS_CLOUD`, więc tu się nie przyda.)

Inne prompty mogą korzystać ze zmiennej `OSTIE_CONTEXT` lub polecenia `ostie current`.

## Użycie

### Sesja

```sh
ostie                 # sesja z default.rc (lub TUI, gdy go brak)
ostie ctx             # poza sesją: wybór w TUI i nowa sesja
ostie ctx dev-krk     # poza sesją: nowa sesja od razu w dev-krk
exit                  # zakończenie sesji
```

bash w sesji wczytuje `~/.bashrc`, a nie `~/.bash_profile`. Jeśli Twoje ustawienia są tylko
w `~/.bash_profile` (częste na macOS), przenieś je do `~/.bashrc` i dodaj
`[ -f ~/.bashrc ] && . ~/.bashrc` do `~/.bash_profile`.

### Przełączanie w sesji

```sh
ostie ctx             # TUI z podglądem szczegółów kontekstu
ostie ctx dev-krk     # przełączenie bez TUI
ostie ctx -           # powrót do poprzedniego kontekstu
ostie                 # w sesji działa tak samo jak "ostie ctx"
```

Przełączenie działa natychmiast, także w jednej linii:
`ostie ctx prod-waw && openstack server list`.

### Informacje o kontekście

```sh
ostie current         # nazwa bieżącego kontekstu (kod 1 poza sesją)
ostie info            # szczegóły bieżącego kontekstu
ostie info dev-krk    # szczegóły innego kontekstu, bez przełączania
ostie info --json
```

```
Context:   prod-waw
File:      ~/.config/openstack/prod-waw.rc
Auth URL:  https://apiserver
Project:   masked (1234567890)
Domain:    user=Default, project=default
User:      jan.kowalski
Region:    krk
Interface: public
Password:  set
```

Hasło nigdy nie jest wyświetlane. Jeśli plik RC zmienił się od załadowania,
`info` to zasygnalizuje — `ostie ctx <nazwa>` przeładuje kontekst.

### Polecenia w innych kontekstach — `exec`

```sh
ostie exec prod-waw -- openstack server list
ostie exec 'prod-*' -- openstack quota show        # wiele kontekstów (wzorzec glob)
ostie exec '*' -e -- openstack token issue         # -e: stop po pierwszym błędzie
```

- Wzorce ujmuj w apostrofy, inaczej rozwinie je powłoka.
- Przy wielu kontekstach przed każdym wynikiem pojawia się nagłówek `==> <nazwa>`
  (na stderr).
- `exec` uruchamia program, nie alias ani funkcję powłoki — w razie potrzeby:
  `ostie exec prod-waw -- zsh -c 'moj_alias'`.
- `exec` nie zmienia kontekstu bieżącej sesji.
- Kod wyjścia: taki jak polecenia (przy wielu kontekstach: 0, jeśli wszystkie się
  powiodły, w przeciwnym razie kod ostatniego nieudanego); 127, gdy polecenia nie
  znaleziono, 126, gdy nie da się go uruchomić; Ctrl+C w terminalu przerywa całą pętlę.

**Skąd `exec` bierze hasło** (w tej kolejności):

1. `--password-stdin` — pierwsza linia standardowego wejścia,
   np. `pass show openstack | ostie exec prod-waw --password-stdin -- openstack server list`
   (stdin musi być potokiem lub plikiem, nie terminalem),
2. `OS_PASSWORD` ze środowiska — w sesji ostie zawsze jest ustawione,
3. pytanie w terminalu,
4. brak terminala (cron, CI) → błąd.

## Bezpieczeństwo

- Hasło nie trafia do plików, historii powłoki ani argumentów procesów.
- Zmienne środowiskowe sesji są widoczne tylko dla Twojego użytkownika i roota.
- Pliki RC nie są wykonywane; wartości z `$` lub `` ` `` są odrzucane.

## Licencja

Copyright (C) 2026 coreIT.pl

Ten program jest wolnym oprogramowaniem: możesz go rozpowszechniać i/lub modyfikować
na warunkach Powszechnej Licencji Publicznej GNU (GNU GPL) w wersji 3 opublikowanej
przez Free Software Foundation lub (według twojego wyboru) dowolnej późniejszej wersji.

Program jest rozpowszechniany w nadziei, że będzie użyteczny, ale **BEZ ŻADNEJ
GWARANCJI**, nawet domyślnej gwarancji PRZYDATNOŚCI HANDLOWEJ albo PRZYDATNOŚCI DO
OKREŚLONYCH ZASTOSOWAŃ. Szczegóły w licencji GNU GPL.

Pełny tekst licencji (po angielsku, wiążący): [LICENSE](LICENSE). Identyfikator SPDX:
`GPL-3.0-or-later`.

### Znaki towarowe

Nazwy „ostie” i „coreIT.pl” oraz powiązane z nimi logotypy identyfikują projekt i jego
autora i **nie** są objęte licencją GPL. Na podstawie sekcji 7(e) GPL-3.0 nie udziela
się żadnych praw do korzystania z tych nazw ani logotypów w rozumieniu prawa znaków
towarowych. Możesz forkować i rozpowszechniać kod na zasadach GPL, ale zmodyfikowana
wersja przekazywana innym musi nosić inną nazwę i nie może sugerować, że jest
popierana przez coreIT.pl lub z nią powiązana. Wskazanie oryginalnego projektu z nazwy
(np. „oparte na ostie”) jest dozwolone.

## Rozwój

```sh
go test ./...
go build ./cmd/ostie
```

### Wydawanie wersji

Wydania buduje [GoReleaser](https://goreleaser.com) w GitHub Actions
(`.github/workflows/release.yml`) po wypchnięciu taga wersji:

```sh
git tag -a v0.1.0 -m "v0.1.0"
git push origin v0.1.0
```

Tagi zgodne z [Semantic Versioning](https://semver.org); tagi z sufiksem
(np. `v1.0.0-rc.1`) publikowane są jako pre-release. Lokalny test budowania wydania,
bez publikowania czegokolwiek:

```sh
goreleaser release --snapshot --clean   # artefakty w dist/
```

Specyfikacja i decyzje projektowe (po angielsku): [SPEC.md](SPEC.md).

To jest tłumaczenie [README.md](README.md) — wersja angielska jest główna.
