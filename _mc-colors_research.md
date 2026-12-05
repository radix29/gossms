# MC boje: goSSMS naspram Midnight Commandera

Status: Retro RGB/menu/glyph, highlight background-i i Details parent red su implementirani.
Datum: 2026-12-05.
Obim: `mc` ostaje nepromenjena Tango referenca; prilagodjavanja se rade samo na `mc - retro`.

Aktuelni fokus posle zahteva u 16:42 i odobrenja u 16:53: parent red u OE Details,
umesto postojeceg header separatora. Odeljak "Fokusirani research: parent red"
ispod ima prednost nad ranijim predlogom uklanjanja separator reda. Parent opcija,
crtanje i callback-i su implementirani; provere i ogranicenja su u novom dnevniku.
Naknadno odobrenje u 17:24 menja aktivaciju na dvoklik i oznaku jedne kolone na
`/..`; najnoviji dnevnik ima prednost nad ranijim single-click/`..` ugovorom.
Naknadno je odobrena i keyboard navigacija, iskljucivo kada isti
`GridShowParentRow` setting i callback zaista prikazuju parent red.

## Cilj i zakljucak

Pribliziti goSSMS `mc - retro` nijansama Midnight Commandera sa dostavljenih screenshot-a,
uz ocuvanje originalne `mc` teme. Prvi zahvat je ogranicen na RGB podatke u paleti.
Sada se razmatraju i male theme-owned opcije za glyph-ove i prikaz, uz jednokratnu
dopunu widgeta koja ih cita. Nema nove teme niti promene config strukture.

**Trenutno settings-only ne omogucava precizno uskladjivanje nijansi.**
goSSMS konfiguracija bira gotovu temu, ali nema pojedinacne RGB override-e,
custom paletu ili skin fajl. Ni `mc` ni `mc - retro` nemaju settings koji bi njihove
pojedinacne nijanse uskladili sa referentnim screenshot-om.

Boje su centralizovane u tuikit paleti. Prvi odobreni zahvat menja samo RGB podatke
u `theme\palette.go`; ne menja widgete, tree renderer, SQL logiku ili MC redesign.
Dodavanje potpuno konfigurabilnih boja je druga, veca promena i nije deo ovog zahvata.

## Implementacioni ugovor posle tri review-a

Ovaj odeljak je aktuelni plan. Dnevnik ispod cuva istoriju predloga; ranije ideje
o promeni `RowShade` radi zebra-off, tri separator mesta, globalnom `Yellow` i
potpunoj zabrani Retro menu kontrastnih prilagodjavanja ovim su zamenjene.
Sva tri trazena review-a plana su zavrsena; nalazi su ugradjeni u ovaj ugovor.
To nije implementacija niti dokaz runtime ponasanja buducih opcija.

Naknadni zahtev korisnika za minimalni zebra preview privremeno odstupa od
zabrane menjanja `GridRowAlt`: samo Retro ga izjednacava sa `PanelBg`, bez novih
zebra opcija. Ovo je vizuelni eksperiment sa poznatim sporednim efektima, ne odluka
da se uvedu `GridDisableZebra` ili dve nove row boje.

| Krug | Model | Nalazi pre korekcija | Status |
|---|---|---|---|
| 1: izvodljivost i obim | Claude Opus 5.5 | 10 | Ugradjene plan korekcije |
| 2: arhitektura i izolacija | GPT 6.2 Sol | 6 | Ugradjene plan korekcije |
| 3: granice i lifecycle | GPT 6.2 Sol | 5 | Ugradjene plan korekcije |

Originalni izvestaji i resolution notes cuvaju se u session artifact-ima.
Posle review-a dodata je palette-only faza za postojece Retro role, opisana
u dnevniku ispod. Menu role i separator glyph su implementirani; ostale nove
opcije/widget mehanika jos nisu implementirane.

### Jedno mesto za vrednosti i kompatibilni default-i

Retro definicija u `theme\palette.go` polazi od postojeceg `mcSkin(vgaColors)` i
postavlja postojece role i nove menu role; ostale nove opcije ostaju plan.
`MC`, `tangoColors`,
Default/Light podaci i postojece
`mcSkin` boje ostaju nepromenjeni. Nova polja ostaju zero/default u drugim
built-in paletama; wrapper/override inicijalizacija je lokalna samo za `MCRetro`.
Widgeti koriste genericke opcije, bez novih provera `ThemeMCRetro`, naziva teme
ili `connectedBranches()`. Postojeci izbor teme i MC tree gate ne menjaju se.

Korisnik je posle R2-01 odobrio nova opciona `Palette` polja, umesto posebnog
settings API-ja. Izgled i ponasanje starih tema moraju ostati isti, ali nije
obecana source kompatibilnost spoljnog positional `Palette{...}` literala:
takav poziv moze zahtevati imenovana polja. U dva pregledana repozitorijuma
takvih poziva nema. Imenovani literali i kopiranje palete ostaju podrzani;
ne uvoditi sporedni registry ili prepoznavanje teme preko RGB vrednosti.

| Polje | Tip | Default za stare/custom palete | Retro vrednost i status |
|---|---|---|---|
| `GridDisableZebra` | `bool`, novo | `false`: postojece pruge | `true`: samo obicni grid redovi bez pruga |
| `GridHideHeaderSeparator` | `bool`, raniji predlog | `false`: postojeca separator linija i red | Odlozeno; nije deo fokusirane parent-row promene |
| `GridShowParentRow` | `bool`, novo | `false`: postojece crtanje i input | `true`: parent red umesto separatora samo u povezanom gridu; implementirano |
| `GridVerticalSeparatorRune` | `rune`, novo | `0`: postojeci ASCII bar | `│`, znak sirine jedne kolone, implementirano |
| `FolderPrefix` | `string`, novo | `""`: bez dekoracije | `"/"`, samo oznaceni Details folder redovi |
| `MenuBarOpenText` | `tcell.Color`, novo | `ColorDefault`: live nasledjuje `MenuText` | `#FFFFFF`, implementirano |
| `PopupMenuText` | `tcell.Color`, novo | `ColorDefault`: live nasledjuje `MenuText` | `#FFFFFF`, implementirano |
| `PopupMenuShortcutText` | `tcell.Color`, novo | `ColorDefault`: live nasledjuje `MenuTextDim` | `#FFFFFF`, implementirano |
| `GridDimText` | `tcell.Color`, novo | `ColorDefault`: live nasledjuje `TextDim` | `#61D6D6`, samo neizabrani grid gutter i `NULL` |
| `TreeSelectedBg` / `TreeSelectedText` | postojece boje | Ne menjati druge palete | `#3A96DD` / `#0C0C0C`, implementirano |
| `Border` / `BorderActive` | postojece boje | Ne menjati druge palete | Oba `#CCCCCC`, implementirano |
| `GridHeaderText` | postojeca boja | Ne menjati druge palete | `#F9F1A5`, implementirano |
| `GridRowAlt` | postojeca boja | Druge teme ne menjati | Minimalni preview: `PanelBg` (`#0037DA`); prethodno `#0030BF` |
| `EditorCurrentLineBg` | `tcell.Color`, novo | `ColorDefault`: live nasledjuje `GridRowAlt` | `#0030BF`, implementirano |
| `GridInactiveSelectionBg` | `tcell.Color`, novo | `ColorDefault`: live nasledjuje `GridRowAlt` | `#0030BF`, implementirano |

Zero/default novih boja se razresava pri citanju aktivne palete, ne kopiranjem
starih vrednosti u nove role pri inicijalizaciji. Tako `p := theme.Default` sa
naknadno promenjenim `MenuText/MenuBar` i dalje koristi sopstvene boje. Novi
helperi vracaju tacan legacy stil kad override nije postavljen. Ako custom paleta
namerno koristi terminalski `ColorDefault` u staroj roli, to se ne normalizuje
u RGB; zahtev za konkretnim RGB vazi za built-in provere, ne za takav custom stil.
Ovo zamenjuje raniju apsolutnu zabranu emitovanja `ColorDefault`.
Klon Retro palete nasledjuje njene eksplicitne opcije, sto je namerno;
druge custom palete zadrzavaju stari izgled.
Separator mora biti validan Unicode scalar i jedan printable terminalski cell.
Zero, invalid scalar, control, combining-only ili wide runa razresava se u
postojeci ASCII `|`; proveriti validnost pre konverzije u string/U+FFFD.
Malformed UTF-8, control ili multiline `FolderPrefix` razresava se u `""`.
Printable vise-celijski prefiks je dozvoljen; ne pretvarati newline/tab u razmake.
Nema novih JSON polja, enum vrednosti, tema, theme editor-a ili novih zavisnosti.

### Palette schema i kontrastne provere

`TestPalettesSetEveryColour` sada refleksijom kastuje svako polje u `tcell.Color`
(`theme\palette_test.go:40-47`). Namerno ga prilagoditi novom ugovoru: proveravati
boje po tipu, i dalje zahtevati svaku postojecu obaveznu boju, a unset dozvoliti
samo imenovanim novim fallback rolama: tri menu role i `GridDimText`.
Proveriti da ih Retro postavlja i da svaka fallback rola u drugim built-in
paletama daje konkretan postojeci RGB stil. Custom terminal-default fallback
posebno mora zadrzati identican legacy stil, bez runtime RGB normalizacije.
Bool/rune/string polja nisu boje i ne smeju izazvati panic; ovo ne menja kontrast.

Novi `StyleMenuBarOpen`, `StylePopupMenu` i `StylePopupMenuShortcut` helperi ulaze
u postojeci `styleFuncs` test registar. Dodati ogranicenu tabelu kontrastnih
pragova po paru paleta/stil: samo `MCRetro` i ta tri nova menu stila dobijaju
prag 3.18:1 za odobrenu belu na `#3A96DD` (referenca 3.188:1). Ne racunati prag
iz boja koje se upravo testiraju, jer bi time regresija promenila i svoj kriterijum.
Postojeci `paletteFloor`, `contrastExempt` i svi ostali pragovi ostaju isti.
Meksa bela `#F2F2F2` je i dalje opcionalni kasniji zahvat, ne deo ovog plana.

### Zebra, separator glyph i geometrija

`GridDisableZebra` se cita samo pri izboru stila obicnog alternativnog reda.
Ne menjati `vgaColors.RowShade` ili `GridRowAlt`: isti postojeci shade koriste
SQL editor current-line highlight i unfocused grid/cell/group selection
(`editor_draw.go:65,427`; `datagrid_draw.go:170,226`). Njihove vidljive razlike
ostaju iste, iako obicni Retro grid redovi vise nisu prugasti.

Zebra-off ipak menja pozadinu odd-row gutter-a i neizabranog `NULL` teksta.
Stari cyan `#3A96DD` ima 3.028:1 na `#0030BF`, a samo 2.574:1 na `#0037DA`.
Zato se uvodi scoped `GridDimText`: Retro `#61D6D6` na panelu ima 4.728:1,
a na sacuvanoj alternativnoj pozadini 5.562:1. Menja samo dim foreground
neizabranih normalnih grid redova; izabrane/oznacene celije i group styling
zadrzavaju svoje postojece puteve. Ne menjati globalni `TextDim`, editor,
status ili menu boje. Grid dim resolver vraca foreground boju, ne uvodi stil
sa slabijim opstim pragom. Stvarno iscrtani Retro gutter/`NULL` parovi moraju
imati bar 4.5:1; druge palete se porede sa tacnim legacy renderingom.
Ovi parovi ne dobijaju menu izuzetak niti slabiji kontrastni prag.

Sve cetiri DataGrid separator lokacije koriste isti genericki glyph resolver:
gutter, obican/header red, kraj group label-a i preostale group kolone
(`datagrid_draw.go:151,209,256,266`). Ne menjati originalne TreeView konektore.
PropertiesDialog-ov sopstveni table header/body bar takodje moze citati taj isti
glyph, uz ocuvanje njegovih stilova i layout-a. On nema DataGrid horizontalni
header separator red, pa se njegov data offset ne pomera ovom opcijom.
Deljeni resolver pripada `core`, tako da ga controls i dialogs mogu koristiti
bez zabranjenog `dialogs -> controls` importa ili `theme -> core` ciklusa.
Palette cuva vrednost rune; ne mora poznavati layout ili core helper.

Sledeci geometrijski plan odnosi se samo na raniji `GridHideHeaderSeparator`,
ne na novi parent red: parent red zadrzava separatorov red i legacy geometriju.
AG chrome/host split i skracivanje header-a zato nisu deo novog fokusiranog zahvata.

Jedan deljeni header/chrome ugovor odredjuje header visinu, data top, status
red i minimalnu visinu. Default: header plus separator 2 reda, ukupno chrome 3;
Retro: header 1 red, ukupno chrome 2. Minimalni draw pragovi su zato 3 odnosno 2.
Isti racun koriste Draw, `dataRows`, cell popup pozicija, rowAtY, drag, scrollbars
i svi input hit-test-ovi; nijedan preostali fiksni `Y+2` ne sme zaobici opciju.
Obuhvatiti `datagrid_draw.go:20,29-30,36,86,110`,
`datagrid_input.go:16,322,430,497,594,612-615` i `datagrid.go:339-343`.

Za novodostupne male kutije postoji eksplicitan clipping ugovor: W=0 nema
grid chrome ni hit target-e; pri W=1 crtati samo vidljivi gutter/separator.
Error column i sve separator/track koordinate moraju ostati unutar bounds,
ukljucujuci donju granicu X; negativna sirina ne postaje separator na X-1.
Pri H=chrome nema data reda niti vertikalnog track-a; H=0/1 ne daje skrivene
row/scrollbar hit target-e. Sacuvati literalni legacy in-grid prikaz i input,
ne ranije eventualno crtanje van kutije u susedni widget.

AG dashboard `agGridChrome = 3`/`len(rows)+3` mora koristiti genericki chrome
racun da Retro ne dobije visak praznog reda. I AG clamp `max(replicaH, 4)`
mora postati chrome plus jedan data red: legacy 4, Retro 3. Promena efektivnog
chrome invalidira i host split pre prvog geometry-dependent input-a ili Draw-a,
sta god dodje prvo, bez oslanjanja na resize ili novo ucitavanje.
Pauziran dashboard sa jednom replikom mora raditi u oba
smera na istim bounds. Propsheet `MinDrawHeight = 4`
ostaje postojeci minimum: veca minimalna kutija nije pogresan header offset.
Njegov grid koristi novi interni racun; druge teme i form fokus ostaju isti.

Grid pamti poslednje koriscene header/prefix layout ulaze. Promena aktivne
palete na istim bounds pokrece remeasure, reclamp scroll-a i reveal selection,
ne samo screen Sync, ali samo kad se efektivni layout zaista promenio.
Promena boja ili prelaz izmedju istih efektivnih layout-a ne sme pomeriti
namerno rucno skrolovan viewport. Merenje i crtanje racunaju identicnu
display sirinu iste dekorisane celije. Zajednicko genericko osvezavanje mora
pre geometrijskog keyboard/mouse input-a sinhronizovati i host rect-ove,
column widths i scroll; tek Draw nije dovoljno. Clamp/reveal radi in-place.
Postojece user-dragged column override sirine se ponovo primenjuju; raw podaci,
sortiranje i selekcija se ne resetuju. Grid bez folder metadata nema prefix efekat.

Pri stvarnoj promeni palette/host layout-a zaustaviti pogodjeni
resize/selection/scrollbar drag. Promena sirine ili scroll-a koju sam aktivni
drag proizvodi ne sme prekinuti taj drag; ovo nije novi reset za svaki remeasure.
Zadrzati capture/suppression owner do release-a, ukljucujuci release van
widgeta, tako da naredni held Button1 nije nov sort/select/activation klik.
Sacuvati vec primenjenu sirinu/markove i odbaciti stari double-click pairing.
Nov press posle release-a radi normalno; equal-layout color switch ne dira drag.
Otvoreni cell menu ostaje na svom postojecem apsolutnom screen anchor-u:
layout ga ne zatvara niti pravi click-through. Njegov normalni close route
mora i dalje predati AG deferred reading. Centrirani Show Value se ne pomera.

### Menu i shared-role obim

Otvoren menu menja boju samo neizabranih naziva gornje trake; izabrani/hoverovani
naziv i popup stavka zadrzavaju postojecu belu/crnu kombinaciju. Zatvorena traka
ostaje crna. Popup/cascade helperi pokrivaju i ContextMenu koji deli menuBox;
disabled label i shortcut ostaju postojeci sivi. DropDown i completion widgeti
nisu menuBox i ne menjaju se usput. Menjaju se boje, ne selection/navigacija.

Postojeci `TreeSelected*` zajednicki menja i obican Plan operator tree selection
u Retro. Current-selected database par ostaje zuta na `#0072BF` u svim paletama.
`GridHeaderText` blazi sve Retro korisnike te iste header role, ukljucujuci TempDB
session i File/Properties header; ne menja `vgaColors.Yellow`, SQL keywords,
Warning ili ChartYellow. Sivi `BorderActive` namerno obuhvata aktivne okvire,
title/tab blokove, thumb, caret i splitter drag samo u Retro.

### Details folder metadata i raw/display granica

Obuhvatiti sva tri proizvodjaca: `childFolderRows`, fallback
`fetchChildObjectsDetail` i Functions-ov `System Functions` red.
Folder kategorije se odredjuju postojecim `isFixedExplorerFolder(NodeType)`,
ne imenom, ikonama, `Expanded` stanjem ili samim tekstom `"Folder"`.
Named schema groups nisu fixed folder kategorije i ostaju bez prefiksa;
konkretne tabele, funkcije i Extended Events sessions takodje ostaju bez njega.
Ovo je Details pravilo nezavisno od IconStyle; postojeca tree dekoracija se ne menja.

Za object liste vec postoji paralelni `objs`; iz njegovog tipa izvesti oznake.
Za Property/Value spojene redove folder flag dolazi iz child loader rezultata
pri konstrukciji, a ne iz Value stringa: property cija je vrednost `"Folder"`
ne sme postati folder. Potreban minimalni metadata carrier u `detailResult` i
`detailRows` cuva te oznake kroz cache, partial/final isporuku, refresh i sort.
Svaka objavljena partial/final etapa nosi sopstveni immutable, row-aligned
snapshot oznaka; final append ne sme mutirati metadata vec objavljene partial
etape. Redovi i njihove oznake se primenjuju zajedno pod postojecim UI/run
guard-ovima. Prazni appended property redovi ostaju neoznaceni. Postojeci
latest/cancel guard ne zamenjuje ownership snapshot-a.
Prazan carrier znaci da nema takvih folder redova; marker mismatch se ne sme
pretvoriti u oznake prethodnog source-a. Nema dodatnog SELECT-a ili expand-a.

Server ownership/race rizik je zaseban postojeci bug, ne deo palette-only faze.
Moze se popraviti nezavisno, pre kasnijeg folder metadata rada; nije Retro
regresija. Server staged loader ima row-ownership problem: posle partial
post-a worker direktno menja inner slice Available Memory/NUMA celija, koje
UI i sort zadrzavaju. Samo kloniranje flags ne uklanja taj race exposure.
U ovoj zahvacenoj putanji worker mora imati svoje redove; inicijalni UI payload
dobija nezavisne outer i inner slice-ove. Memory/NUMA backfill se objavljuje
kao vrednosti i primenjuje samo nad UI-owned redovima u guarded UI callback-u,
uz postojeci width refresh. Final disk append koristi odvojene worker-owned
redove, bez alias-a sa objavljenim partial redovima ili njihovim oznakama.
Sacuvati vidljivi Loading -> memory/NUMA -> disk tok; guarded backfill cuva
postojeci sort, cursor i scroll. Ne odloziti backfill do disk query-ja niti
ponovo instalirati intermediate source tako da se resetuje korisnikov izbor.
Final rezultat ide postojecom final/cache rutom, bez usputne promene njenog UX-a.
Ovo je source-proveren ownership
rizik, ne rezultat izvrsene race provere; evidentiran je u open threads.

goSSMS RowSource implementira genericku opcionalnu folder-row capability u
tuikit-u, uz postojeci raw `Row()` ugovor. Prefix samo dekorise celiju 0 pri
crtanju i merenju eligible normalnog reda; ne menja rows, rowObjs, nodeKey,
cache, clipboard, Show Value,
drill matching ili SQL nazive. Sort/resort prebacuje folder oznake istom `perm`
mapom kao rowObjs, ukljucujuci `SetSourceReordered`. Tuikit ne poznaje NodeType,
ne prepoznaje rec `"Folder"` i ne sadrzi goSSMS dependency.
Standardni tuikit `PermutedSource` takodje prosledjuje folder capability
istom shown-to-base mapom, uz false fallback. Ne menjati obavezni `RowSource`
ugovor niti shape `PermutedSource` strukture. Capability je nezavisna od
`RowKind` i `NullSource`; njihov kombinovani source ne sme izgubiti group
layout, null markere ili folder oznake posle reorder-a.
Group label-i zadrzavaju svoj poseban render i nisu uzorci column-width
merenja, cak i ako kombinovani source nudi folder capability.
Za normalnu prvu celiju formirati isti display tekst `prefix + raw cell`
jednom za merenje i grapheme-aware clipping. Ne sabirati odvojene sirine
prefix/raw stringa: na njihovoj granici moze nastati jedan grapheme.
Pri uskom user override-u dekoracija se clip-uje sa celijom, bez izlaska
preko separatora; horizontalno uklonjena kolona 0 ne ostavlja slash iza sebe.

### Obavezne provere implementacije

Zadrzati literalne Default/Light/MC pins u
`TestTreeViewEmphasisDrawsCurrentStyle` i
`planview.TestTreeSelectedNodeColors`; promeniti samo obicnu MCRetro
selection granu na literalni cyan/tamni par. Ne uklanjati MCRetro case i ne
zamenjivati sve ocekivane vrednosti samom testiranom paletom.
Current-selected yellow/blue literal ostaje u svim case-ovima.

Potrebni fokusirani rendering/hit-test slucajevi: sva cetiri glyph mesta i
group rows; zebra-off uz sacuvan editor/current-line i inactive selection;
header/no-header sa popup, drag i scrollbar koordinatama; minimum i uski grid;
Dark/Light/MC/custom -> Retro -> nazad na istim bounds, sa scroll-om na dnu,
selected poslednjim redom i user width override-om; otvoren/zatvoren meni,
cascade/context popup i disabled shortcuts; folder/property collision,
Programmability i System Functions, objekti/schema groups bez slash-a,
refresh/cache/sort i raw copy/Show Value/drill bez nove database runde.
Postojeci Fabric/activity/AG testovi koji koriste Retro ostaju ukljuceni;
njihove legitimne Retro-specific row koordinate se azuriraju, druge ne.
Dodati rendered gutter/`NULL` parove, custom terminal-default fallback,
kombinovani folder/RowKind/NullSource kroz `PermutedSource`, immutable
partial/final flag snapshot i pauzirani AG theme switch bez resize/poll-a.
Input-before-Draw proveriti na literalnim novim AG Y+8/legacy Y+9 koordinatama
za paused one-replica fixture, i na pomerenom Details column boundary-ju.
Held drag test ukljucuje continuation, release van widgeta i sledeci fresh
press; open cell menu test ukljucuje deferred AG reading i normalan close.
W=0/1, H=0..3 testovi crtaju na nonzero X/Y uz sentinel susedne celije.
Glyph provere gledaju sva cetiri separator mesta, ne zabranjuju legitimni
`|` u podatku; prefix provere ukljucuju invalid/control/combining/wide i
vise-celijski tekst, user override, horizontalni scroll i group label.
Menu provere gledaju stvarno iscrtani label, tick, shortcut i cascade marker,
ne samo helper rezultate. Details copy proveriti kroz pravi Show Value UI;
obicni Details cell Copy nije wired, pa se raw grid Copy testira odvojeno.
Race test mora pokrenuti pravi staged Server loader sa stub replies,
drain/draw partial tokom memory/NUMA obrade i zatim final disk red; test
koji samo prosledjuje unapred napravljene payload-e ne pokriva ownership bug.

Pre kodiranja cuvati baseline other-theme renderinga; posle implementacije
proveriti boje, glyph-ove, geometriju i input, ne samo Palette polja.
Pokrenuti relevantne tuikit/gossms testove, njihove propisane static provere i
stvarni build za screenshot A/B. Fokusirana staged-load race provera obavezna
je za nove oznake koje prelaze postojecu goroutine granicu, iako sam pipeline
ostaje isti. API/pattern pravila dopuniti u owning README/ARCHITECTURE
i gossms UI rules; CHANGELOG/RELEASE se ne menjaju bez zasebnog korisnickog zahteva.

## Fokusirani research: parent red umesto header separatora

Datum: 2026-12-05, zahtev u 16:42, implementacija odobrena u 16:53.
Status: ugovor je implementiran i proverena je UI mehanika, kako dnevnik navodi.
Dopuna postojeceg research-a je bolja od novog
dokumenta: koristi vec uvedene Retro role/glyph i eksplicitno zamenjuje raniji
predlog uklanjanja separatorovog reda, a ne otvara novu temu ili redesign.

Plan je zatim direktno pregledan kroz sest tematskih prolaza: correctness,
arhitektura, granice/lifecycle, detaljna logika, testovi i hardening. Pet nalaza
ispravljeno je na nivou plana. To nisu nezavisni multi-model review-i niti
runtime provera; originalni nalazi i resolution notes su u session artifact-u
sa izvornim parent-row plan nalazima. Korekcije su ugradjene u ugovor ispod.

### Zahtev i najmanji potpuni obim

OE Details koristi postojeci drugi red grida, odmah ispod zaglavlja, kao parent
link. Ne dodaje se data red niti menja pozicija prvog podatka. Zaglavlja nisu
uslov: ista funkcija radi za Name/Type, Property/Value, Columns, Statistics i
svaku drugu Details tabelu. Ne zavisi od folder/object tipa niti icon style-a.

| Broj stvarnih kolona grida | Parent red |
|---|---|
| 0 | Nema parent celija ni click target-a |
| 1 | Prva celija `..`, bez `UP-DIR` |
| 2 ili vise | Prva `/..`, druga `UP-DIR`, sve ostale eksplicitno prazne |

Levi klik na prvu celiju vodi tacno jedan nivo gore ako parent postoji.
Korisnik je dodatno zahtevao: na server-level Details, gde server nema parent,
isti klik ne radi nista. Nema refetch-a, promene selekcije, statusa ili greske.
Druga celija je opis,
ne drugi link; prazne celije, gutter i vertikalni separator nisu linkovi.
Parent znaci stvarni `currentNode.Parent`, ukljucujuci schema group, ne
`listingParent()` koji za pojedine operacije preskace grupu.

Jedina nova palette opcija je predlozeni `GridShowParentRow bool`: zero/false
cuva legacy; `MCRetro` dobija true. MC, Dark i Light ostaju false. Kopija bilo
koje palete moze je ukljuciti; renderer ne proverava ime teme, RGB ili MC tree gate.
Nema JSON polja, Options kontrole, novih boja, SQL kolona ili dependency-ja.
Ovo nije globalni hide-separator: grid bez host parent capability ostaje identican.

### Izvor i potvrda izvodljivosti

| Izvor | Postojece ponasanje i posledica za plan |
|---|---|
| tuikit `controls\datagrid_draw.go:20-36,85-87` | Header Y, separator Y+1, podaci Y+2; vertikalni track pocinje na Y+2 |
| tuikit `controls\datagrid.go:339-343` | `dataRows()` je H-3; novi red ne menja kapacitet |
| tuikit `controls\datagrid_input.go:300-345,609-620` | Separator nije data row; novi link se presrece pre `rowAtY`, bez lazne row selekcije |
| tuikit `controls\datagrid_draw.go:169-216` | `drawRow` deli widths/scroll i left-align header putanju; prazne kasnije celije treba proslediti, ne izostaviti |
| tuikit `controls\datagrid_columns.go:16-31,84-103` | Auto width koristi header/data; kratak drugi header ne garantuje prostor za sest slova `UP-DIR` |
| tuikit `controls\datagrid_input.go:204-249` | Overlays i held gesture imaju prednost; press se arm-uje posle `press()` |
| tuikit `controls\datagrid.go:368-389` | `SetData`/`SetError` resetuju gesture i double-click state |
| goSSMS `internal\tui\detail_browser.go:458-496` | Panel vec cuva grid ownership kroz gesture i daje overlay-u prvi pristup |
| goSSMS `internal\tui\detail_browser.go:522-545` | `newDetailBrowser` je mesto za app-owned callback, kao refresh/drill |
| goSSMS `internal\tui\detail_browser_drill.go:35-47,105-112` | Vec postoje retired guard i `oe.tree.Select(c)` za navigaciju iz Details |
| tuikit `controls\treemodel.go:241-243`; `controls\treeview.go:424-429` | `Select` koristi ID, skroluje do prikazanog cvora i prijavljuje selekciju; nevidljiv ID ne radi nista |
| goSSMS `internal\tui\object_explorer.go:615-618`; `app_explorer_data.go:171-182` | Selekcija otkazuje pending drill/follow i poziva normalni `ShowNodeDetails` |

Put je: parent link -> tree Select -> handleSelect -> onNodeSelected ->
ShowNodeDetails. Ne pozivati poslednju metodu zasebno: to bi dupliralo fetch i
moglo pokazati parent Details bez stvarne promene tree selekcije.
Navigacija ne zahteva novi catalog SELECT; parent Details koristi postojeci
cache ili svoj uobicajeni loader. Postojeci seq/cancel guards ostaju autoritet
za partial/final rezultate dok korisnik nastavi gore ili ponovo selektuje dete.

### Predlozeni API i ownership

Za ovaj fiksni parent ugovor jednostavnije je od ranije pomenutog proizvoljnog
`SetHeaderNavigationRow(cells, onActivate)` dodati dva opciona DataGrid callback-a:

```go
OnParentClick     func()
CanNavigateParent func() bool
```

Ova imena su sada implementirani API. `OnParentClick == nil` znaci da host
nije povezao parent funkciju. Nil predicate uz callback znaci enabled, kao
uobicajeni opcioni Enabled predicate; goSSMS ga uvek daje. Palette flag i
povezani callback odredjuju prikaz, predicate odredjuje samo da li klik sme
aktivirati navigaciju. Cita se na UI goroutine pri fresh press-u, a action
ponovo proverava validnost.
Grid zna samo genericki parent koncept, broj svojih kolona i standardne oznake;
ne zna SQL, explorerNode, app, conn, cache niti stvarna imena zaglavlja.

Callback-i se vezuju jednom u `App.newDetailBrowser`, ne instaliraju za svaki
rezultat. Predicate/action citaju aktuelni `db.currentNode`, ne zatvaraju
stari node/parent u closure. Proveriti nil, retired current/parent i da ByID
jos vraca iste live instance, kao i `app.isConnected(resolveConn(currentNode))`.
Live node moze privremeno ostati u modelu nakon zatvaranja konekcije; samo
ByID/Retired provera nije dovoljna za obecani disconnect no-op. Predicate i
action koriste isti host helper, koji ne reconnectuje niti menja status.
Parent koji vise nije prikazan ne sme otvoriti
Details van tree selekcije; `tree.Select` tada bezbedno ne radi nista.
Ne expandovati ili reloadovati ancestors samo radi ovog linka.

Server root nije razlog da se vrati horizontalna linija: parent red ostaje
nacrtan prema broju kolona, ali `CanNavigateParent` vraca false i klik je no-op.
Isti bezbedni no-op vazi za nil currentNode, retired node/parent ili parent
koji nije vise live u modelu. Ne izmisljati parent iz profila, History ili druge
konekcije. Nula kolona nema parent celije ni hit target. Ovo zamenjuje raniju
root-fallback preporuku separatora posle korisnikovog eksplicitnog dopunskog zahteva.

Loading, prazna lista i fetch error nisu sami po sebi zabrana navigacije:
ako postoji validan parent i bar jedna stvarna kolona, link ostaje dostupan.
`SetError` daje jednu kolonu, pa tada ide `..`. Novi loading moze privremeno
imati nula kolona, pa nema linka do prve isporuke. Cache, backfill i sort ne
upisuju navigaciju u payload; nema novih metadata preko goroutine granice.
Fokus ostaje u Details kao kod postojece child navigacije; tree selekcija se
menja bez simulacije klika u drugom panelu.

### Crtanje, sirine i input bez promene vertikalne geometrije

Header ostaje Y, parent/separator Y+1, podaci Y+2, status poslednji red;
H-3, minimum H=3 i svi postojeci scrollbar/AG/propsheet offset-i ostaju isti.
PropertiesDialog nije ovaj grid i ne dobija parent red.

Deljeni parent visibility uslov za draw i input zahteva palette flag, callback,
bar jednu kolonu, W>0 i H>=3. H=2 ne sme imati parent hit target na status
koordinati Y+1 dok Draw nista ne prikazuje. Prva celija daje click target samo
kada njen clipped text span ima pozitivnu sirinu; W=1/2 ili nonpositive
error width ne stvaraju nevidljiv link. Sve nove koordinate ostaju u rect-u.
Ovo ne trazi usputnu popravku legacy clipping-a u nepovezanim gridovima.

Parent red koristi `StyleGridRow`, postojece `GridBorder` i live
`core.GridVerticalSeparatorRune()`. Nema zebra/selected/current-line boje:
link nije izabrani data red. Sve njegove celije su left-aligned, cak i kada
ista kolona numericke podatke right-alignuje. Prazne kasnije celije crtaju
pozadinu i svoje separatore; ne sme ostati stara horizontalna linija.

Red je vertikalno fiksan, ali prati logicke kolone pri horizontalnom scroll-u,
kao header: `/..` pripada koloni 0, `UP-DIR` koloni 1. Kada je kolona 0
skrolovana van prikaza, nema linka na novoj prvoj vidljivoj koloni. Ne lepiti
`/..` na pogresnu kolonu niti resetovati scroll da bi link stalno bio vidljiv.
Stalno vidljiv, horizontalno sticky link bio bi zasebno prosirenje.

Ukljuceni parent red mora ucestvovati u efektivnoj auto sirini prve dve kolone,
ali ne u data sampling-u ili auto-align klasifikaciji. Koristiti DisplayWidth
i postojece padding/clamp/override/fill redoslede. Na obicnim default widths
`UP-DIR` ne sme postati `UP-...` samo zato sto header ima cetiri slova.
Rucno suzena kolona, mali max width ili uzak viewport i dalje legitimno klipuju
tekst; ne ignorisati user override radi linka. Natural data widths ostaju baza;
efektivni racun je natural width -> max sa parent text width+padding kada je
red prikazan -> postojeci max-width clamp -> user override -> postojeci fill.
Ne dodavati parent minimum posle clamp-a. Error-mode width W-2 ostaje njegov
postojeci poseban racun; `..` se klipuje u tu sirinu, bez parent minimum-a.
Policy-only true/false promena koristi sacuvane natural widths, bez dodatnog
RowSource sampling-a; pending data/width promena zadrzava normalni remeasure.

Live true/false moze promeniti samo efektivne widths. Promena parent availability
menja samo dozvolu klika, ne izgled, widths ili scroll.
Sinhronizovati ih pre draw i geometry-dependent input-a na istim bounds,
ukljucujuci header resize, ne tek posle resize-a prozora. Ne raditi SetData,
reset selekcije ili bezuslovni reveal na promenu palete. Equal-effective
color switch ostavlja scroll/drag na miru. Width promena koja zaista pomera
granice zbog spoljne promene parent policy-ja prekida stari geometry drag uz
suppression do release-a; ne pretvarati naredni held Button1 u fresh press.
Sirina koju sam aktivni separator drag menja ne prekida taj drag. Ne siriti
ovu invalidaciju na obicne data-width refresh-e ili gridove bez parent capability.

Parent hit-test koristi iste clipped kolone kao crtanje, Y+1 i vidljivi
unutrasnji span kolone 0, bez gutter-a/separatora. Clickable je celija, ne samo
tri nacrtana karaktera. Samo fresh Button1 aktivira, jednom i samo kada predicate
dozvoljava. Root press se ipak claim-uje kao inert gesture do release-a:
resend preko data reda ne sme postati selekcija. Right-click nema
cell menu ni navigaciju, wheel ostaje normalni scroll. Drag iz data reda preko
parent linka nastavlja selection/edge scroll, nikada ne navigira.

Poseban rizik: callback moze odmah ucitati cached parent, pozvati SetData i
resetovati gesture. Parent action treba dispatchovati nakon press bookkeeping-a,
uz inert ownership koji prezivi taj synchronous reset do release-a. Ne osloniti
se samo na Arm pre callback-a, jer ga resetView uklanja. Proveriti i async
partial/final koji stigne dok se isti klik drzi: suppression treba ostati
vezan za fizicki press, ne za trenutni source. Host panel ownership takodje
mora opstati. Double-click par se resetuje; dva prava klika sa dva release-a
mogu ici dva nivoa gore, ali resend jednog klika ne sme.

Minimalni konkretni mehanizam je parent-only physical-press latch odvojen od
`g.gesture` i resetView: arm-uje se za svaki parent-cell press, i enabled i
root no-op, pre action dispatch-a. SetData/SetError ga ne ciste. ButtonNone
ga resetuje na ulazu u HandleMouse, pre early return-a context menu/viewer-a;
ako je parent latch bio held, tada se cisti i njegov preostali inert
`g.gesture` owner, da root no-op sa overlay-consumed release-om ne ostane latched.
Zapamtiti prethodni held verdict za return: release claimed parent gesture-a
je handled, ali obican ButtonNone hover bez gesture-a nije handled.
Nakon tog bookkeeping-a overlay i dalje prvi obradjuje akcije. Suppression
provera je pre bounds/data hit-test-a, da held event van grida ne postane
fresh press. Obicne data gesture reset semantike ostaju iste. Ako se callback
ili palette flag ukloni dok je parent press held, suppression traje do release-a.

Dodatni parent-activation PressLatch prati fizicki press i kad pocne u data
redu ili overlay-u. SetData ga ne resetuje: held data press koji posle source
update-a predje na parent red ne sme aktivirati navigaciju. Ovaj fresh verdict
gatuje samo parent action, ne menja reset/navigaciju obicnih data gesture-a.

### Nezavisnost od podataka i granice obima

Parent red nije RowSource/RowKind red i nema lazni data index -1 u callback-ima.
Ne ulazi u RowCount/status, sort/permutation, rowObjs/base/reload, NULL,
selection/markove, Copy/Copy All, Show Value, Delete ili child drill matching.
Ne resavati ga prepend-om u rows: to bi pomerilo object mapping i ugrozilo Delete.
Enter, Space, Up/Down, Home i Page keys ostaju vezani za postojece data redove.
Keyboard parent shortcut nije trazen i nije deo ove promene.

Ne uvoditi GridHideHeaderSeparator, FolderPrefix, GridDimText, novi row type,
AG chrome racun ili deferred ChartSectionBg u istom zahvatu. Postojeci
Server Details shared-row ownership problem ostaje zasebno dokumentovan;
parent crtanje ne menja worker payload-e i nije razlog da se ta popravka spoji.

### Fokusirane provere pre nego sto se promena nazove zavrsenom

| Provera | Obavezni ishod |
|---|---|
| Palete | Retro true, ostale false; custom MC/Dark sa true radi bez theme-name gate-a |
| Shape/render | 0/1/2/4 kolone, razlicita zaglavlja, numeric align, prazne kasnije celije; prvi data red ostaje Y+2 |
| Izolacija | Palette false ili callback nil cuva separator, podatke, geometriju i input; Retro/custom opt-in menja samo predvidjeni Details prikaz |
| API default-i | Callback nil nema capability; callback sa nil predicate aktivira; false predicate crta red ali klik je no-op |
| Width/live | Kratka druga kolona pokazuje UP-DIR na default-u; override/clip/fill/scroll i true-false na istim bounds rade pre input-a |
| Klik | Samo prva vidljiva logicka celija; ne glyph separator, gutter, druga/prazna kolona, right-click ili held data drag |
| Lifecycle | Root prikazuje red, klik ne menja tree/Details/status niti pokrece fetch; isto za zatvorenu konekciju sa jos live node-om; nil/retired su no-op; cached/uncached parent i empty/error/partial ostaju uskladjeni |
| Gesture | Parent i data press sa SetData pre release-a ne postaju nova parent aktivacija; root/flag-off/callback-nil, overlay release i sledeci fresh press rade |
| Width precedence | Max cap i override se postuju, error width ostaje isti; sopstveni resize drag traje; policy-only switch ne cita RowSource ponovo |
| Podaci | Selection/sort/rowObjs/Copy All/Delete ne vide parent red; obicni double-click i Show Value ostaju isti |
| Clipping | Nonzero X/Y, W=0/1/2, H=0..3 i error width; bez nacrtanog text span-a nema parent action-a; sentinel van bounds ostaje netaknut |
| Overlay/fokus | Otvoreni menu/viewer i chart tooltip imaju postojecu prednost; parent akcija ne pravi click-through niti menja fokus proizvoljno |

Koristiti postojece tuikit grid render/gesture testove i goSSMS
detail_browser/drill/cancel/sort fixtures; testirati ishode koji padaju bez
promene, ne samo novu bool vrednost. Library tests/build/vet/staticcheck,
goSSMS relevantni TUI tests/build/vet/staticcheck/deadcode i stvarni novi
preview A/B protiv separated-highlights baseline-a. Proveriti klik sa
pravim tree parentom, Property/Value i jednom kolonom; fake-only screenshot
ne dokazuje app navigaciju. Ne koristiti niti menjati korisnikove DB objekte.
Ako implementacija promeni async shared state, dodati odgovarajucu race proveru;
samo UI callback-i ne zahtevaju novi worker ili goroutine mehanizam.

Predvidjena produkciona mesta su tuikit palette, grid draw/input/columns i mala
parent helper/state dopuna, plus app wiring u Details. API i pravila dokumentovati
u owning tuikit README i goSSMS UI rules kada se implementiraju. Ako novi helper
dobije zaseban TUI fajl, dodati ga u ARCHITECTURE package map istom promenom.
Plan-review sam po sebi nije runtime dokaz; naredni dnevnik belezi sprovedene provere.

## Dnevnik promena i trenutno stanje

### 2026-12-05: automatski parent fokus praznog Details-a

Novootvoreni Details bira prvi data red, a prazna tabela automatski bira vidljivi
`/..`; Enter odmah vraca na parent bez prethodnog Up. Tuikit ovaj fallback racuna
iz praznog izvora, odvojeno od eksplicitnog parent fokusa koji Refresh cuva.
Nema novog setting-a ni theme-name gate-a. Separator mode ostaje nepromenjen.
Fokusirani testovi su reprodukovali staro ponasanje; obe suite i static provere
prolaze. ConPTY proverava empty/nonempty u cetiri teme, custom Default parent
setting i inertni prazni root. Preview: `gossms-empty-parent-preview.exe`.
Prethodni korisnicki preview nije zamenjen niti zatvoren.

### 2026-12-05: Databases Details prikazuje fiksne podfoldere

Databases Details sada ukljucuje System Databases i Database Snapshots po istim
pravilima kao Explorer, kroz zajednicki `databasesSubfolders`. Filter korisnickih
baza ne skriva foldere; Azure i prisustvo system/distributor baza ostaju uslovi
Explorera. Ostale folder celije su prazne, a size backfill pomera indekse preko
folder redova i ne dodaje SQL upite. Prefiks ostaje palette-owned.
Fokusirani testovi/race, TUI suite, build, vet, staticcheck i deadcode prolaze.
ConPTY potvrduje oba foldera, prazne celije, ispravne velicine, Enter i dvoklik u
sve cetiri teme. Preview: `gossms-databases-folder-shortcuts-preview.exe`.

### 2026-12-05: podesivi prefiks fiksnih Details foldera

Nova palette opcija `GridFolderPrefix` je string: `/` u Retro, prazna u drugim
built-in paletama. Nema theme-name ili `is MC Retro` gate-a. Fiksni UI folderi
prikazuju `/Tables`, `/Views`, `/Security` i slicno; objekti i schema grupe ne.
`CellPrefixSource` dekorise samo crtanje i merenje, pa cache, copy, Show Value,
sort i drill koriste originalna imena. Live promena prefiksa osvezava sirine.
Custom Default sa `//`, prazna Retro opcija i sve cetiri built-in teme su provereni,
uz Enter navigaciju u stvarnom ConPTY terminalu. Nisu dodati SQL upiti.
Odvojeni build: `gossms-details-folder-prefix-preview.exe`.

### 2026-12-05: Details Enter i zavrseni code review

Enter na selektovanom child/folder redu sada koristi postojeci drill-down put.
Korisnik je odobrio ovo u svim temama, bez novog setting-a. Parent navigacija
ostaje vezana za `GridShowParentRow`; separator-mode grid ne dobija parent fokus.
Single-click bira podatak, a property Enter ne otvara Show Value.

Zavrsena su cetiri code-review kruga; korisnik je odlucio da se peti i sesti
preskoce. Ispravljeni su hidden-selection/held-gesture slucajevi, prekidi
double-click para, inertni root fokus i Enter nad stale/nonlive modelom.
Poslednji krug je dodatno reprodukovao i popravio dva slucaja:

- Same-view Refresh/re-sort sada cuva `/..` fokus, uz korisnicko odobrenje.
  Zapamceni data kursor se vraca kroz `SetCursorCell`, bez arming-a mouse gesture-a.
  Plain source replacement i novi objekat i dalje resetuju parent fokus.
- Panic repair cisti parcijalne redove, object mapping i chart state pre
  originalnog error prikaza; Enter vise ne moze otvoriti skriveni child objekat.

Tuikit full suite/build/vet/staticcheck, goSSMS TUI suite/build/vet/staticcheck/
deadcode i fokusirane race provere prolaze. Finalni ConPTY potvrdjuje child Enter
u Dark, Light, MC i Retro, parent mouse/keys, legacy separator, inertni root,
tab interruption i queued Refresh/re-sort/panic slucajeve. Nema novih SQL upita.

Najnoviji odvojeni produkcioni build je `gossms-details-enter-reviewed-preview.exe`.
Privremeni fixture nije ostao u repozitorijumu. Korisnicki prozori i root exe nisu
menjani; nema commit-a. Ovo zavrsno stanje ima prednost nad istorijskim
"review jos u toku" belezenjima ispod.

### 2026-12-05: keyboard parent fokus kroz isti setting

Po odobrenju korisnika, plain Up iz prvog data reda fokusira `/..`; Enter poziva
postojeci parent callback, a Down vraca na prvi data red. Gate je isti
`GridShowParentRow` plus callback/vidljivost, bez naziva teme ili dodatnog setting-a.
Separator-mode gridovi zadrzavaju postojece strelice i Enter. Root Enter je inertan.

Parent fokus je zaseban od zapamcenog data kursora. SelectedRow/SelectedCell/
SelectionBounds vracaju -1, selected-row i copy API-ji nemaju data selekciju,
a Show Value ne otvara staru data celiju. Source reset i eksplicitni data
selection setter uklanjaju taj fokus. Interni preserve/reorder putevi koriste
zapamceni data kursor, ne chrome sentinel. Mouse data klik vraca data selekciju.

Fokusirani keyboard testovi su prvo reprodukovali nedostupan parent, pa prolaze
posle dopune; ukljucuju custom palette opt-in, separator izolaciju, empty/root,
modifikovane strelice, data/copy razdvajanje, reset fokusa i reorder. App test
proverava sinhronizaciju tree/Details i root no-op kroz isti setting. Zavrsni
code review i runtime provera ove dopune jos su u toku.

Prvi code-review krug je nasao novi view-state bug: Refresh dok je `/..` fokusiran
citao je SelectedCell sentinel, pa gubio dragged sirine, scroll i data kursor.
Regression test je reprodukovao cursor 0/0 umesto 15/1, scroll 0 umesto 10 i
sirine 6/11 umesto 27/19. Tuikit sada izvlaci zapamceni data polozaj kroz
`CursorCell`; host cursorForReload koristi taj accessor, dok selection/copy
API-ji ostaju bez data selekcije na parentu. Test sada prolazi, zajedno sa
controls testovima, parent/Refresh integracijom i static proverama.

Keyboard i mouse ConPTY provere vec su prosle na sinhronizovanom fork main-u
`7fe89f8b`. Noviji build sa R1 Refresh ispravkom je
`gossms-mc-retro-parent-keyboard-r1-preview.exe`; pokrenut je kao zaseban
korisnicki prozor. Preostali review krugovi jos su u toku.

### 2026-12-05: parent na dvoklik i `/..` u svakoj tabeli

Po novom zahtevu parent navigaciju aktivira samo dvoklik prve celije, u standardnom
tuikit intervalu od 500 ms. Jedan klik i held resend ne navigiraju. Prva celija
sada uvek prikazuje `/..`, ukljucujuci tabelu sa jednom kolonom; druga, kada postoji,
prikazuje `UP--DIR`, sa dve crtice od prethodne dopune. Levo ostaje jedan razmak.

Parent click tracker je odvojen od data/resize trackera. Source reset, intervening
drugi target, overlay ili onemogucena akcija prekidaju pending par. Dovrsen par se
trosi: treci klik ne navigira na sledeci parent. Server-root je i dalje inertan;
opcija ostaje podrazumevano ukljucena samo u MC Retro.

Novi regression testovi su prvo reprodukovali staru single-click aktivaciju i
nedostajucu kosu crtu, pa prolaze posle promene. Tuikit full tests/build/vet/
staticcheck i goSSMS TUI tests/build/vet/staticcheck/deadcode prolaze. ConPTY
potvrdjuje single-click no-op, dvoklik kroz vise parent nivoa, `/..` u jednoj
koloni, held resend i root no-op, uz nepromenjene scene u ostale tri teme.
Novi preview je `gossms-mc-retro-parent-double-click-preview.exe` u session
artifact-ima; prethodno otvoreni korisnicki prozor nije zamenjen niti zatvoren.

### 2026-12-05: konfigurabilni parent red, podrazumevano samo MC Retro

Implementiran je odobreni fokus: `Palette.GridShowParentRow` je true samo u
MCRetro. Default/Dark, Light i MC ostaju false. Tuikit renderer koristi opciju
i host callback, nikada ime teme. Custom kopija bilo koje palete moze je ukljuciti,
ali grid bez callback-a zadrzava separator. PropertiesDialog layout nije promenjen.

DataGrid-ov novi parent helper crta u starom separator slot-u: jedna kolona `..`,
vise kolona `/..`, `UP-DIR`, pa prazne celije sa separatorima. Header nazivi i
numeric align ne uticu na oznake. Data top ostaje Y+2 i kapacitet H-3; parent nije
deo source-a, selekcije, sortiranja, object mapping-a, kopiranja ili row count-a.
Efektivne sirine ukljucuju parent oznake pre clamp-a, user override-a i fill-a,
bez menjanja natural data sirina. Error width ima postojeci poseban racun.

Details vezuje `OnParentClick` i `CanNavigateParent` jednom. Zajednicki host
helper proverava current/parent nil, retired, ByID identitet i otvorenu konekciju,
pa normalni TreeModel.Select pokrece postojeci selection/details lifecycle.
Server root ostaje sa nacrtanim redom i inert klikom, bez statusa ili refetch-a.
Parent press ima odvojeni persistent Gesture: source reset ga ne uklanja,
a release ga cisti pre overlay early return-a, zajedno sa preostalim inert owner-om.
Fresh PressLatch dodatno sprecava da held data press posle source reset-a postane
parent aktivacija; obicni data reset/input putevi ostaju isti. Ovaj edge case je
tokom zavrsne provere prvo reprodukovan novim testom, pa popravljen.
Spoljna promena parent policy-ja koja pomeri kolone suppress-uje stari drag;
sopstveno resize pomeranje i obicne teme zadrzavaju svoje puteve.

Fokusirani novi testovi su prvo pali na starom rendereru: separator je ostao
linija, UP-DIR sirina nije postojala i parent callback se nije aktivirao.
Nakon integracije prolaze shape/palette, raw copy, width/override/cap/live,
scroll/target/small-bounds, error/blank-column i gesture testovi. App testovi
prolaze za cached i uncached parent, source update dok je klik held, sve cetiri
teme, root, closed connection, foreign-ID i retired node.

Tuikit full tests/build/vet/staticcheck i goSSMS TUI tests/vet/staticcheck/deadcode
su prosli. Doc-link provera je uhvatila raniju research referencu ka session-only
review artifact-u; pointer je zamenjen cinjenicom, bez novog exemption-a.
Posle zavrsne PressLatch popravke sve ove provere su ponovljene i prolaze,
ukljucujuci novi data-press/source-reset regression test. Produkcioni preview
i terminal fixture su ponovo izgradjeni; cetiri teme ponovo prolaze ConPTY harness.

Stvarni ConPTY harness poredi produkcioni parent preview sa sacuvanim
separated-highlights baseline-om: editor i Operator Summary scene su identicne
u sve cetiri teme, ukljucujuci Retro grid bez parent callback-a. Poseban test
binary vozi pravi App event loop, OE tree, Details i cached fixture podatke:
Retro 4-column -> 1-column -> Property/Value -> server navigacija prolazi;
held resend ostaje na istom parentu; root klik ostavlja ceo ekran identican.
Dark/Light/MC separator klik takodje ostavlja ceo ekran identican.
Ovo nije SQL Server live test niti dokaz novog SQL-a: novi SQL nije dodat.
Uncached postojeceg loader-a put zasebno je pokriven gosmotest app testom.

Test runner resetuje config home u TestMain, pa terminal fixture eksplicitno
postavlja izabranu temu umesto da pretpostavi da cita spoljasnji temp config.
Prvi pogresno temirani fixture run ispravljen je samo u harness-u.
Privremeni fixture source je posle build-a sklonjen iz repozitorijuma u session
artifact-e; produkcioni kod nema fixture flag ili test hook.

Novi odvojeni produkcioni preview je `gossms-mc-retro-parent-row-preview.exe`,
u session artifact-ima. Nije pokrenut kao korisnicki prozor, nije zamenjen
root gossms.exe, stari prozori nisu zatvarani. Nema commit/push/tag operacija.

### 2026-12-05: tri odvojene row/highlight uloge

Korisnik je odobrio razdvajanje: postojeci `GridRowAlt` za zebra pozadinu,
novi `EditorCurrentLineBg` za tekuci red editora i novi
`GridInactiveSelectionBg` za izabrane grid redove/celije kada fokus ode drugde.
Inactive znaci da izbor i dalje postoji, ali grid trenutno ne prima tastaturu;
to nije brisanje izbora niti selekcija teksta u editoru.

Retro ostavlja obicne parne/neparne redove na `PanelBg` (`#0037DA`) i eksplicitno
postavlja obe nove boje na postojeci `vgaColors.RowShade` (`#0030BF`). Default,
Light i MC ne postavljaju override-e: unset live nasledjuje njihov `GridRowAlt`,
ukljucujuci namerni terminalski `ColorDefault` custom palete. Renderer nema
theme-name uslov ni RGB konstante. Ovo su palette role, ne novi JSON/Options
color editor.

`StyleEditorCurrentLine().GetBackground()` koriste oba editor draw puta
(normalni i wrapped), uz nepromenjene syntax foreground-e, text selection,
search matches i postojeci opt-in prekidac. `StyleGridInactiveSelected` koristi
normalni cell/row renderer i selected group row; focused grana ostaje ista.
Ostale grid pozadine, tekst podataka, layout, navigacija i podesivi `│` separator
nisu menjani.

Oba nova stila su registrovana u kontrastnoj matrici bez novih izuzetaka ili
snizavanja pragova. Completeness allowlist je prosiren samo za dve stvarno dodate
opcione boje; Retro ih mora eksplicitno postaviti. Testovi proveravaju nezavisne
live boje na vec napravljenim widgetima, normal/wrapped editor, group/obicne
inactive i focused selekcije, i tacan legacy fallback sa terminalskim default-om.
Novi rendering testovi su pali pre povezivanja override-a i sada prolaze.
Puna validacija je zavrsena: tuikit svi testovi, build, vet i staticcheck;
goSSMS svi TUI paketi, build, vet, staticcheck i `deadcode -test ./...`.
Formatiranje i doc-link provere prolaze.

Realni ConPTY A/B poredi prethodni flat-rows/separator preview sa novim
`gossms-mc-retro-separated-highlights-preview.exe`. Dark, Light i MC imaju
identicne sve screen celije u pet editor/summary stanja. Retro menja samo
pozadinu trenutnog reda i inactive selected celija sa `#0037DA` na `#0030BF`;
obicni parni/neparni redovi ostaju na `#0037DA`. Foreground-i, tekst, koordinate,
kontinualni `│` i black-on-cyan text selection ostaju identicni.
Verifikacija ne koristi SQL konekciju niti korisnicki config; svi test procesi
su ugaseni. Novi exe je odvojen, root exe i korisnikov trenutni prozor nisu
zamenjeni niti zatvoreni.

### 2026-12-05: minimalni zebra preview i podesivi separator

Posle razmatranja prekidaca i zasebnih primary/secondary row boja, korisnik je
zatrazio najmanji vizuelni eksperiment: samo `p.GridRowAlt = p.PanelBg` u Retro
initializeru. Pozadina alternativnog reda prelazi sa `#0030BF` na `#0037DA`.
Sam zebra eksperiment nema novih row boja, menjanja `vgaColors.RowShade`,
shared `mcSkin` ili drugih tema. Preview se gradi odvojeno od korisnikovih
aktivnih exe fajlova.

Namerno se za ovaj preview ne razdvajaju ostali potrosaci `GridRowAlt`.
Editor current-line i neaktivne grid/cell selekcije zato gube zasebnu shade
pozadinu; ostali foreground i selection mehanizmi ostaju isti. Cyan dim tekst
na alternativnom redu ima slabiji kontrast: prethodnih 3.028:1 postaje 2.574:1,
kao na primarnom redu. `GridDimText` se ne dodaje u ovom minimalnom eksperimentu.
Korisnik zeli da vidi ove posledice pre odluke o slozenijem resenju.

Zatim su kao moguce razdvajanje razmotrene `EditorCurrentLineBg` i
`GridInactiveSelectionBg`: Retro bi zadrzao prethodni `#0030BF` za oba
isticanja, a druge palete bi live nasledjivale `GridRowAlt`. To nisu selekcija
teksta ni nova primary/secondary row shema. Ove dve role jos nisu dodate;
trenutni preview i dalje pokazuje posledice izjednacavanja zajednicke boje.

Korisnik je potom odobrio i `GridVerticalSeparatorRune` u istoj promeni.
Dodato je samo to opcionalno rune polje: Retro bira kontinualni `│`; Default,
Light i MC ga ostavljaju zero i zadrzavaju ASCII `|`. Boja i dalje dolazi iz
postojecih stilova, bez promene `GridBorder` ili dialog foreground-a.

Deljeni `core.GridVerticalSeparatorRune()` live cita aktivnu paletu i prihvata
samo validan Unicode scalar koji je printable i zauzima jednu terminalsku
kolonu. Zero, negativni/surrogate/out-of-range, control, combining-only i wide
znaci vracaju ASCII bar. Validacija prethodi pretvaranju u string. Core mesto
izbegava postojeci `core -> theme` import ciklus koji bi napravio theme helper.
Sva cetiri DataGrid mesta i oba PropertiesDialog header/body mesta koriste isti
resolver; sirine, input, horizontalne linije, header red i TreeView konektori
nisu menjani. Ostale odlozene palette opcije nisu dodate.

Palette completeness provera sada razlikuje boje od rune polja; postojece
obavezne boje i isti uski menu allowlist ostaju provereni. Novi testovi pokrivaju
invalid glyph fallback, live promenu vec napravljenog grida/dialoga, sve cetiri
teme, custom znak i grouped/gutter/header/body separatore. Rendering testovi su
prvo pali na starim hardcoded barovima, pa prosli posle povezivanja resolvera.
Puna validacija je zavrsena: tuikit svi testovi, build, vet i staticcheck;
goSSMS svi TUI paketi, build, vet, staticcheck i `deadcode -test ./...`.
Formatiranje i doc-link provere prolaze.

Realni ConPTY A/B poredi menu preview sa novim
`gossms-mc-retro-flat-rows-separator-preview.exe`, bez SQL konekcije ili izmene
korisnickog config-a. Dark, Light i MC imaju identicne sve screen celije
(tekst/foreground/background) u pet editor/summary stanja. U Retro se menjaju
samo shade pozadina `#0030BF -> #0037DA` i grid znak `| -> │`; foreground-i i
koordinate ostaju isti. Parni/neparni grid redovi sada imaju istu pozadinu.
Editor trenutni red takodje dobija osnovnu plavu, dok realno oznacen tekst
zadrzava isti black-on-cyan par `#0C0C0C / #3A96DD`.

Operator Summary koristi inactive-selection stil i kada preuzme tastaturu,
u oba A/B binarija; zato je njegov selection uzorak proveren kao postojeci
`GridRowAlt` potrosac, ne kao novi active-selection regresion. Belina selected
teksta ostaje ista, a posebna pozadina nestaje kao i kod ostalih inactive celija.
Svi verifikacioni procesi su ugaseni. Korisnikov menu preview PID 67772 ostaje
aktivan; root exe nije zamenjen, niti je kombinovani preview otvoren kao desktop
prozor. Dve predlozene zasebne background role ostaju neimplementirane.

### 2026-12-05: odlozena ideja sekundarne Activity Monitor pozadine

Korisnik je zatrazio konfigurabilnu sekundarnu pozadinu za sivi Activity Monitor
header sa screenshota, sa duboko plavom `#001E8C` (`RGB 0, 30, 140`) u MC Retro.
Ideja je sacuvana samo za kasnije razmatranje. Korisnik ce naknadno odluciti
da li je zeli; nije odobrena za implementaciju niti je sledeci korak.

Pozadina vec dolazi iz postojece `Palette.ChartSectionBg`, ne iz hardcoded sive
u rendereru. `mcSkin` je trenutno vezuje za `c.Gray` (`#555555` u Retro).
`StyleChartSectionText` i `StyleChartSection` je citaju live; Activity Monitor
njima puni Fabric header/chrome i SQL header, a istu pozadinu koristi tab traka.
To je vec centralizovana, konfigurabilna sekundarna chart/dashboard pozadina.

Minimalni predlog je samo `MCRetro.ChartSectionBg = tcell.NewRGBColor(0, 30, 140)`
u initializeru u `palette.go`. Nije potrebno dodavati duplikat `SecondaryColor`,
menjati `c.Gray`, uvoditi theme-name uslov u rendereru ili JSON/Settings editor.
Default, Light i originalni MC zadrzavaju svoje postojece vrednosti.

Opseg postojece role ukljucuje i dashboard section trake, poput `Pool capacity`,
ne samo gornji header. To treba zadrzati vidljivim u planu: ako se kasnije zeli
iskljucivo header, potrebna je zasebna header rola sa legacy fallback-om.
Panel, plot, grid header, kontrole i tooltip pozadine nisu predmet ovog zahteva.
Pre implementacije proveriti kontrast oba postojeceg foreground para, rendering
Fabric/SQL headera i section traka, uz realni binary A/B za sve cetiri teme.

Izvori: tuikit `theme\palette.go:156-176,466-468`, `theme\styles.go:245-251`;
goSSMS `internal\tui\activity_monitor_draw.go:18-48,60-78`.

### 2026-12-05: tri menu role i genericki renderer

Na odobrenje korisnika dodate su samo `MenuBarOpenText`, `PopupMenuText` i
`PopupMenuShortcutText`. `MCRetro` ih u `palette.go` postavlja na postojecu
`vgaColors.White` (`#FFFFFF`); Default, Light i MC ih ne postavljaju, nego
live nasledjuju sopstvene `MenuText`/`MenuTextDim`. Nema bele u rendereru,
novog theme-name uslova, JSON polja ili Settings editora.

`MenuBar` menja samo obicne nazive dok je dropdown otvoren; zatvoreni nazivi
i neiskorisceni bar/toolbar ground ostaju stari. Shared menu row renderer
koristi nove popup role za plain label/tick i shortcut/cascade marker,
ukljucujuci ContextMenu i sve cascade nivoe. Selected/disabled grane,
okviri, separators, navigacija, sirine i input ostaju nepromenjeni.
Zasebni DropDown/completion widgeti nisu menjani.

Unset custom override vraca tacan legacy stil, cak i namerni terminalski
`ColorDefault`. Kloniranje Default sa kasnije promenjenim MenuText ostaje live;
tri role su nezavisne i custom paleta moze koristiti razlicite foreground-e.
Nova polja podrazumevaju vec odobreno ogranicenje za spoljne positional literale.

Completeness allowlist sada obuhvata samo tri stvarno dodate menu boje;
svaka stara obavezna boja i Retro eksplicitni override ostaju zahtevani.
Tri nova style helpera su registrovana u kontrastnim testovima; samo njihova
MCRetro entries dobijaju fiksni 3.18:1 prag. `paletteFloor`, globalni
`contrastExempt` i svi ostali pragovi nisu menjani. Ostale planirane opcije,
ukljucujuci `GridDimText`, nisu dodate unapred.

Rendering testovi pokrivaju open/closed traku, root/cascade/context label,
tick/shortcut/marker, selected/disabled stilove, nezavisne custom boje i
live promenu otvorenog popup-a. Retro ocekivanja su prvo pala na starom
rendereru; fokusirane theme/controls provere sada prolaze.

Puna validacija je zavrsena: tuikit `go test -count=1 ./...`, build, vet i
staticcheck; goSSMS isti skup uz `deadcode -test ./...`. Sve provere prolaze,
ukljucujuci doc-link test i gofmt/diff formatiranje.

Izolovani ConPTY A/B poredi prethodni palette-roles preview sa novim
`gossms-mc-retro-menu-preview.exe`. Dark, Light i MC imaju identican tekst,
foreground i background svake screen celije u pet stanja: closed, open,
closed-again, context i cascade. Retro plain nazivi otvorene trake, popup
label/shortcut i neselektovani cascade red prelaze sa `#0C0C0C` na `#FFFFFF`,
uz isti cyan `#3A96DD`. Selected/disabled redovi, selected cascade, zatvorena
traka i traka iznad otvorenog ContextMenu ostaju nepromenjeni.

Tri nezavisno otvorena fixture plana daju realni cascade sa selected i plain
child redom; oba su proverena. Nema SQL konekcije ni izmene korisnickog config-a.
Svi verifikacioni procesi su ugaseni; korisnikov prethodni preview PID 14496
ostaje aktivan. Root `gossms.exe` nije zamenjen niti je novi preview pokrenut
kao desktop prozor. Server ownership bug nije menjan.

### 2026-12-05: palette-only postojece Retro role

Na zahtev korisnika prvo se implementira sve sto postojece `palette.go` role
vec podrzavaju. `MCRetro` polazi od istog `mcSkin(vgaColors)` i lokalno menja
samo cetiri postojeca polja; zajednicki builder i `MC` ostaju netaknuti.

| Retro rola | Pre ove faze | Sada |
|---|---|---|
| `TreeSelectedBg` | `#007ACC` | `#3A96DD` |
| `TreeSelectedText` | `#FFFFFF` | `#0C0C0C` |
| `BorderActive` | `#55FFFF` | `#CCCCCC`, jednako postojecem `Border` |
| `GridHeaderText` | `#FFFF55` | `#F9F1A5` |

Obican Tree/Plan selection dobija tamni tekst na cyan, header manje jarku zutu,
a aktivni okvir postojecu sivu neaktivnog okvira. Zadrzani su current-selected
database zuta/blue par, globalni Yellow/SQL keywords/chart boje i sve druge
palete. Shared BorderActive/header efekti su oni vec odobreni u review planu.

Nema novih Palette polja, widget logike ili config promena u ovoj fazi.
Zebra i header separator ostaju, vertikalni bar je i dalje ASCII, meni ne dobija
nova open/popup stanja, Details nema novi slash. Ne dodavati mrtve opcije
koje widgeti jos ne citaju, niti globalno menjati `TextDim`/`MenuText`/`RowShade`
da bi se zaobisla buduca generic podrska. Server ownership bug ostaje zaseban.

Tri postojeceg tree rendering testa dobijaju literalni Retro cyan/dark par,
uz sacuvane Default/Light/MC i current-selected literalne vrednosti.
Plan test je sada neutralno nazvan `TestTreeSelectedNodeColors`, jer nije vise
svaka tema white-on-blue. Prva dva Retro ocekivanja su prvo pala na staroj paleti;
puna goSSMS provera otkrila je jos postojece literalno OE ocekivanje u
`TestExplorerSelectionColorsAllModes`, azurirano samo za obican Retro selection.
Validacija zavrsena: puna tuikit suite/build/vet/staticcheck; puna goSSMS suite
otkrila je navedeni OE literal, pa su posle korekcije ponovo prosle cele
`internal\tui` i `planview` suite, uz build/vet/staticcheck/deadcode.
Postojeci kontrastni testovi/pragovi nisu menjani.

Stvarni stari/novi goSSMS binary vozeni su kroz izolovani ConPTY, bez SQL-a:
aktivni OE okvir, File > Open header i Tree tab ucitanog fixture plana.
Sva tri nova Retro para su literalno proverena. Dark, Light i MC imaju
identicne screen cells/stilove u A/B Plan prikazu, uz iste okvir/header vrednosti.
Privremene konfiguracije su izolovane i obrisane, procesi zatvoreni.
Poseban `gossms-mc-retro-palette-roles-preview.exe` je izgradjen i proveren;
root `gossms.exe` i raniji korisnicki preview procesi nisu menjani.

### 2026-12-05: preview prebacen sa MC na MC Retro

1. Prvi preview je privremeno primenio sest novih RGB vrednosti na `MC`, uz cuvanje
   originalnog `tangoColors` skupa. Taj preview vise nije trenutno stanje izvornog koda.
2. Na zahtev korisnika, `MC = mcSkin(tangoColors)` i njen originalni komentar vraceni
   su tacno na verziju pre preview-a. Originalni Tango skup i zajednicka funkcija
   `mcSkin` takodje su provereni kao identicni lokalnom `HEAD`.
3. Istih sest promenjenih RGB vrednosti preneto je na `vgaColors`, koji koristi
   `MCRetro`. Ostale Retro vrednosti nisu preuzete iz Tango preview-a: zadrzani su
   njeni postojeci green/red/yellow/white, bright boje i dialog kontrastne nijanse.

| Color-set polje | MC Retro pre | MC Retro sada | Uloge koje se menjaju |
|---|---|---|---|
| `Black` | `#000000` | `#0C0C0C` | Tamni tekst menija, statusa, inputa i selekcije; dialog tekst |
| `Blue` | `#0000AA` | `#0037DA` | Panel, editor, grid header, splitter; blue dialog akcenti |
| `Cyan` | `#00AAAA` | `#3A96DD` | Meni, status, grid selekcija, input i aktivni button; dim panel tekst |
| `LightGray` | `#AAAAAA` | `#CCCCCC` | Obican tekst, okviri, dialog i tooltip pozadine |
| `PanelShade` | `#000078` | `#002BAA` | Tree hover nijansa |
| `RowShade` | `#00008C` | `#0030BF` | Alternativni grid redovi; zebra ostaje ukljucena |

Nije menjana posebna OE selekcija (`TreeSelectedBg` / `TreeSelectedText`), current
selection par, `BorderActive`, title/focus mapiranje, config enum ili nazivi tema.
Za prikaz ovih promena bira se postojeca tema **mc - retro**, ne **mc**.

Provera ovog koraka: puna tuikit test suite, ukljucujuci postojeci contrast floor za
sve palete, prosla je bez izmena testova ili snizavanja kontrastnih pragova. Originalna
MC/Tango definicija i zajednicko mapiranje provereni su direktnim poredjenjem sa `HEAD`.

### 2026-12-05, 13:14: trece poredjenje i sledeci mali zahvat

Nova slika ima 2492 x 1103 piksela: Midnight Commander je levo, goSSMS Retro desno.
Uzorkovanje dominantnih boja potvrduje zajednicki panel `#0037DA`, meni `#3A96DD`,
tekst `#CCCCCC` i tamni tekst `#0C0C0C`. Te osnovne nijanse ne treba ponovo menjati.
Desno su dodatno izmereni zebra shade `#0030BF`, aktivni cyan `#55FFFF` i zasebna
tree selection pozadina `#007ACC`.

Details selekcija vec ima tamni tekst na odgovarajucem cyan-u; tree selekcija jos
ima beli tekst na drugoj plavoj. Razlog je potvrdjen u izvoru: `mcSkin` za obican
tree selected par koristi `Default.TreeSelectedBg` / `Default.TreeSelectedText`.
Promena osnovnog `Black` ili `White` zato nece resiti taj red.

| Predlog | Sada | Cilj | Obim i posledice |
|---|---|---|---|
| Tamni tekst na obicnoj tree selekciji | `#FFFFFF` na `#007ACC` | `#0C0C0C` na `#3A96DD` | Podesiti oba `MCRetro.TreeSelected*` polja, samo za Retro. Current-selected par ostaje zaseban. |
| Blaza zuta za `Property` / `Value` heading | `Yellow = #FFFF55` | `#F9F1A5` | Samo RGB vrednost; isto blazi SQL keywords, warning i yellow chart uloge. Bold se ne menja. |
| Malo meksa bela | `White = #FFFFFF` | `#F2F2F2` | Samo RGB vrednost; odnosi se na white uloge Retro color-seta, ne na nasledjenu tree selekciju. |
| Manje fluorescentan cyan | `BrightCyan = #55FFFF` | Kandidat `#61DDDD` | Samo RGB vrednost; zajedno blazi aktivne naslove, okvire, scrollbar, SQL brojeve, Info i chart heading. Nije izmerena MC nijansa. |
| Diskretnija zebra, bez ukidanja | `RowShade = #0030BF` | Kandidat `#0034CE` | Samo RGB vrednost; ostaje blaga razlika prema panelu `#0037DA`. Nije MC file-panel boja. |

Za tree nije dovoljno samo staviti crni tekst na postojecu plavu: kontrast
`#0C0C0C` na `#007ACC` je 4.337:1, ispod Retro praga 4.5:1. Predlozeni cyan/tamni
par daje 6.135:1. Potrebna je mala Retro-only inicijalizacija palette polja; to nije
izmena TreeView renderer-a, ali nije ni zamena jedne postojece RGB konstante.
Ne menjati `Default` ili zajednicki `mcSkin` tako da se promeni originalni MC.

Blaza zuta daje 7.094:1 na panelu. Kandidat `BrightCyan = #61DDDD` daje 5.039:1 na
panelu i 4.578:1 na postojecem sivom chart-section ground-u. Svetliji Campbell-like
cyan `#61D6D6` nije predlog za globalnu zamenu: na tom sivom ground-u daje samo
4.295:1. Diskretnija zebra zadrzava 5.489:1 za obican sivi tekst.
Ovo su numericke provere kandidata, ne rezultat test suite sa primenjenim izmenama.

Sivi aktivni title preko `MCRetro.BorderActive = #CCCCCC` ostaje zasebna opcija.
Vise lici na MC sa slike, ali menja i aktivni okvir/thumb, pa smanjuje razlikovanje
fokusa. Ne zamenjivati globalni `BrightCyan` sivom, jer bi time i SQL/chart/Info
uloge izgubile cyan. Za prvi naredni preview najveci efekat imaju tree par i blaza
zuta; ostala tri RGB predloga su opcionalna. Nijedan predlog iz ovog koraka jos
nije implementiran, a originalna MC paleta ostaje van obima.

### 2026-12-05: uklanjanje zebra redova i linije ispod heading-a

Na narednoj slici korisnik pita za uklanjanje zebra redova i horizontalne linije
ispod grid heading-a, samo za Retro, uz ocuvanje drugih tema. Ovo je analiza
mogucnosti; ni jedna od ove dve izmene jos nije primenjena.

**Zebra je jednostavna RGB izmena:** `vgaColors.RowShade = #0037DA`, isto kao
postojeci `Blue`. Time `MCRetro.GridRowAlt` postaje jednak `PanelBg`, bez menjanja
DataGrid renderer-a, broja redova, selekcije ili bilo koje druge palete.
To se odnosi na sve gridove u Retro temi, ne samo na Object Explorer Details.

**Linija ima dve razlicite varijante.** `datagrid_draw.go:29-30` crta je bojom
`GridBorder` na `GridHeader` pozadini. Retro-only `GridBorder = GridHeader` moze
vizuelno da je sakrije bez promene geometrije. Ali prazni separator red ostaje,
a isto `GridBorder` polje boji vertikalne separatore kolona i gutter granicu.
Na neizabranim uniformno plavim redovima nestali bi i oni; na cyan selekciji
ostali bi plavi, ne neutralno sivi. To nije izolovana promena samo heading linije.
`GridBorder` je sada izveden iz `LightGray`, pa se ne sme menjati globalni
`LightGray` da bi linija nestala: time bi se promenili tekst i dialog pozadine.

Ako treba ukloniti samo heading liniju i njen zauzeti red, uz ocuvanje vertikalnih
separatora, potrebna je mala opcija za DataGrid/paletu, ukljucena samo za Retro.
Ostale teme moraju zadrzati postojeci default. Ovo vise nije RGB-only zahvat:
crtanje, visina podataka, mouse hit-test, drag, popup pozicija i scrollbar moraju
koristiti isti novi header offset. Trenutno Draw koristi `Y+2`, `dataRows()` je
`max(0, H-3)`, a input i scrollbar takodje racunaju od `Y+2`.

Najmanji sledeci zahvat je zato iskljuciti zebra bojom. Za heading liniju treba
zasebno izabrati: sakrivanje zajedno sa drugim grid separatorima ili pravo,
theme-scoped uklanjanje uz malu izmenu widgeta. Ne menjati originalni MC.

### 2026-12-05: kontinuirani vertikalni grid separatori

Korisnik primecuje da goSSMS stampa ASCII `|`, dok MC koristi kontinuirani box-drawing
separator `│`. Izvor potvrdjuje tri mesta u `datagrid_draw.go`: gutter granicu
na liniji 151, obican cell separator na 209 i group-row separator na 256.
Tree konektori vec koriste box-drawing znakove i nisu predmet ovog predloga.

Zamena sa `│` je mali zahvat: oba znaka zauzimaju jednu terminalsku kolonu,
pa nisu potrebne promene sirine kolona, selekcije ili mouse koordinata.
Ipak, znak nije RGB podatak i trenutno nema podesavanja za njegov izbor.
Globalna zamena tri `|` literala promenila bi i druge teme, sto nije cilj.

Za Retro-only rezultat potrebna je mala theme-scoped glyph opcija: postojeci
default ostaje `|`, a Retro bira `│`; ista opcija se koristi na sva tri mesta.
To zahteva malu dopunu palete/opcije i crtanja, ne redesign widgeta ili promenu
config JSON-a. Ako horizontalni header separator ostane, njegovi preseci sa
vertikalnim linijama predstavljaju odvojenu doradu; sama zamena glyph-a menja
vertikalne delove, ne dodaje automatski `┼` na horizontalnom redu.

Status: predlog je evidentiran, nije implementiran. Originalni MC i ostale teme
moraju zadrzati postojeci izgled, a Retro plain/group/gutter prikaz proveriti zajedno.

### 2026-12-05, 13:20: bela slova otvorenog menija i popup stavki

Novo poredjenje pokazuje dve odvojene razlike. U MC-u, dok je dropdown otvoren,
ostali nazivi na gornjoj menu traci postaju beli; zatvaranjem se vracaju na crno.
Unutar dropdown-a i submenija obicne dostupne stavke i shortcut tekst su beli,
dok izabrana stavka ostaje bela na crnoj pozadini. U Retro preview-u obicne
dostupne popup stavke i ostatak gornje trake ostaju crni na cyan-u.

Izvor potvrdjuje zajednicki stil: `MenuBar.Draw` u `menu_bar.go:127-141` koristi
`StyleMenuBar` za sve nazive osim otvorenog/hoverovanog, koji koristi
`StyleMenuSelected`. `menuRowStyles` u `menu_item.go:180-191` koristi isti
`StyleMenuBar` za obican popup label i `StyleMenuDim` za shortcut. `menuBox.paint`
u `menu_box.go:108-124` koristi zajednicku pozadinu za dropdown i cascade nivoe.
Selected bela/crna kombinacija vec postoji; disabled stavke ostaju zasebno sive.

| Podesavanje | Potrebna mala izmena | Sta mora ostati isto |
|---|---|---|
| Svi menu-bar nazivi beli dok je meni otvoren | Retro-only aktivni foreground kada je `openMenu >= 0`; zatvaranje vraca normalni foreground | Samo otvoreni/hoverovani naziv zadrzava crnu selection pozadinu; originalni MC i druge teme se ne menjaju |
| Beli enabled popup/submenu label i shortcut | Odvojiti popup normalni label/suffix od zatvorene menu trake | Selected bela/crna i disabled sive stavke ostaju razlikovane; zajednicki cascade prikaz obuhvata podmenije |

To je mali zahvat u theme ulogama i izboru stila, bez promene navigacije ili
geometrije. Nije samo promena jednog RGB podatka: globalni `MenuText = White`
ucinio bi i zatvorenu traku belom, a menjanje zajednickog stila moze zahvatiti
druge cyan kontrole. Aktivna traka i popup moraju dobiti zasebno scoped bojenje.

**Kontrast je stvarno ogranicenje.** Bela `#FFFFFF` na trenutnom cyan-u `#3A96DD`
daje 3.188:1; meksa MC-like bela `#F2F2F2` daje 2.848:1. Obe su ispod postojeceg
Retro praga 4.5:1 za citljiv tekst. Selected bela na `#0C0C0C` daje 19.562:1
i nije problem. Zato nije dovoljno odvojiti stilove i direktno staviti belu:
takav rezultat sa istom cyan pozadinom ne bi prosao postojecu contrast proveru.

Bez snizavanja pragova moguca je tamnija pozadina za aktivnu menu traku i popup:
na primer `#F2F2F2` na kandidatu `#006494` daje 5.771:1. To vise nije tacno
podudaranje sa svetloplavim MC popupom sa slike. Alternativa je zadrzati tamni
tekst na trenutnom cyan-u. Izbor izmedju te dve citljive varijante jos nije donet;
testove ne menjati niti dodavati kontrastne izuzetke radi podudaranja screenshot-a.

Status: oba menu predloga samo su evidentirana. Nisu menjani menu stilovi,
boje, disabled ponasanje, originalna MC paleta ili bilo koja druga tema.

### 2026-12-05, 13:23: belo-sivi TreeView okvir sa svih strana

Korisnik zeli da Retro Directory Tree / Object Explorer okvir bude belo-siv
svuda, kao MC, umesto plavih/cyan delova uz belo-sivu donju liniju.
`TreeView.Draw` u `treeview.go:440-449` bira `StyleBorder` kada nije aktivan,
odnosno `StyleActiveBorder` kada je aktivan, i isti stil predaje celom `DrawBox`.
Sam TreeView zato nema zasebno podesavanje boje donje ivice. Bez novog snimka
nije potvrdjeno da opisani donji sivi potez pripada bas njegovom box-u.

U Retro paleti `Border = LightGray = #CCCCCC`, a `BorderActive = BrightCyan =
#55FFFF`. Najmanji palette-only predlog je Retro-only `BorderActive = Border`,
odnosno `#CCCCCC` u oba stanja. Time sve strane i uglovi pravog tree okvira
dobijaju istu nijansu; ne menjaju se dimenzije, glyph-ovi ili input logika.
To je podesavanje zasebnog palette polja pri inicijalizaciji Retro, ne promena
osnovnog `BrightCyan` RGB podatka.

Ovo zajednicko polje menja i druge aktivne okvire, aktivne tab/title blokove,
scrollbar thumb i active block/caret uloge. Aktivni i neaktivni okvir vise se
nece razlikovati bojom. Originalni MC ostaje nepromenjen ako je override samo
u `MCRetro`. Ne menjati globalni `BrightCyan` sivom, jer bi time i SQL/chart/Info
uloge postale sive. Ako se zeli promeniti iskljucivo TreeView okvir, uz cuvanje
ostalih Retro aktivnih akcenata, potrebna je dodatna tree-specific palette
uloga ili opcija; to je mali, ali siri zahvat od jednog postojeceg polja.

Status: korisnicki zahtev je evidentiran kao predlog; boja okvira jos nije menjana.

### 2026-12-05, 13:26: dozvoljen Retro kontrast i theme-owned opcije

Korisnik prihvata slabiji kontrast za Retro kada je nameran deo podudaranja sa MC-om.
To obuhvata prethodno razmotrene bele menije na svetloplavom cyan-u i slabije
razlikovanje aktivnog/neaktivnog belo-sivog okvira. Raniji zahtev za tamnijom menu
pozadinom vise nije uslov za Retro alignment. Originalni MC i druge teme ostaju
nepromenjeni; njihove postojece kontrastne granice se ne snizavaju.

Kontrastne provere treba da razlikuju namerne Retro menu parove od regresija.
Ne preskakati testove niti globalno snizavati sve stilove: dogovorene MC-like
menu parove evidentirati kao zaseban Retro zahtev, a ostali tekst zadrzati pod
postojecim proverama. Ova odluka jos nije primenjena u paleti ili testovima.

**Predlozeni pravac:** paleta moze da poseduje ne samo boje nego i male display
opcije. Widget jednom dobija genericko citanje tih opcija; posle toga razlike
izmedju tema ostaju u njihovim definicijama, ne u proverama imena teme unutar
TreeView, DataGrid ili MenuBar koda.

| Zahtev | Predlozeno palette podesavanje | Postojeci default / Retro vrednost |
|---|---|---|
| Grid bez zebra redova | Postojeci `GridRowAlt` | Druge teme ne menjati; Retro izjednaciti sa `PanelBg` |
| Kontinuirani vertikalni separator | Novi `GridVerticalSeparatorRune` | Nenavedena vrednost zadrzava ASCII bar; Retro bira `│` |
| Bez heading linije i njenog reda | Novi `GridHideHeaderSeparator` | Zero/default `false` cuva postojeci layout; Retro bira `true` |
| Tamni tekst na cyan tree selekciji | Postojeci `TreeSelectedBg` / `TreeSelectedText` | Druge teme ne menjati; Retro `#3A96DD` / `#0C0C0C` |
| Belo-sivi okvir | Postojeci `Border` / `BorderActive` | Druge teme ne menjati; Retro oba `#CCCCCC` |
| Blazi grid heading | Postojeci `GridHeaderText` | Retro moze dobiti `#F9F1A5` bez obaveznog menjanja SQL keywords |
| Bela menu traka samo dok je otvorena | Novi `MenuBarOpenText` | Nenavedena vrednost nasledjuje `MenuText`; Retro bira belu |
| Beli popup/submenu label i shortcut | Novi `PopupMenuText` / `PopupMenuShortcutText` | Nenavedene vrednosti nasledjuju postojece `MenuText` / `MenuTextDim`; Retro bira bele |

Imena novih polja su predlog, ne postojeci ili implementirani API. Za rune treba
sacuvati postojeci fallback za custom palete; nove boje treba da prate vec postojecu
konvenciju nasledjivanja nenavedenih boja. Grid separator mora ostati znak sirine
jedne terminalske kolone. Disabled stavke, current tree selection,
selected bela/crna menu par i druge semanticke razlike ne menjaju se usput.

Ovo nije moguce bez ikakve izmene koda: grid mora da procita rune i zajednicki
header offset, a menu mora da procita open-state i popup foreground. To je mala
jednokratna dopuna mehanizma, ne hardcoded Retro grana. Vrednosti `│`, izbor bez
linije i konkretne boje ostaju na jednom mestu u Retro definiciji palete.

Palette podesavanja su i dalje Go definicije u `theme\palette.go`, uz rebuild.
Ona nisu automatski novi JSON settings ili kontrole u Tools > Options. Takav
runtime editor/serialization bio bi zaseban zahvat i sada nije potreban.

Status: smer je dokumentovan; jos nema novih palette polja, widget dopuna ili
promene testova. Primenjenih sest Retro RGB vrednosti ostaje dosadasnje stanje.

### 2026-12-05, 13:36: slash samo ispred Details folder redova

Korisnik zeli MC ekvivalent: folders dobijaju `/`, a files odgovaraju obicnim
properties bez prefiksa. Na dostavljenoj slici to znaci `/Tables`, `/Views`,
`/External Resources`, `/Programmability`, `/Query Store`, `/Security` i ostale
folder redove; `Name`, `State`, `Recovery Model`, `Collation` i druge properties
ostaju bez `/`. Ne dodavati slash svakom navigabilnom SQL objektu samo zato sto
double-click moze otvoriti njegove podatke; konkretna tabela nije folder kategorija.

Predlog je genericka theme opcija `FolderPrefix`, sa praznim stringom kao
postojecim default-om i `"/"` samo u Retro paleti. Prazna vrednost iskljucuje
dekoraciju; opcija ne menja postojece TreeView icon-style i slash projektovanje.
To su palette definicije, ne automatski novi JSON settings ili Options kontrola.

Postojeci kod vec ima informaciju za prikaz sa slike: `childFolderRows` u
`detail_browser_drill.go:147-163` gradi folder redove iz postojeceg child loader-a,
sa `detailFolderValue = "Folder"` u Value koloni. Server i Database Details ih
spajaju sa obicnim Property/Value redovima. Nije potreban novi SELECT niti novo
ucitavanje children samo radi dekoracije.

Folder status treba preneti kao metadata iz tog postojeceg izvora, ne pogadjati
po nazivu `Tables`/`Views` niti tretirati svaku property vrednost `"Folder"` kao
folder. Tuikit ne treba da zna SQL NodeType ili da parsira rec `"Folder"` u gridu:
goSSMS klasifikuje red, a genericki display/prefix mehanizam prikazuje marker
iz palete samo na prvoj celiji stvarnog folder reda.

**Prefiks mora biti display-only.** `drillMatch` sada cita prvu celiju preko
`db.grid.Row(row)` i poredi je sa originalnim child label-om; sortiranje, reload
identitet i row-to-object mapiranje takodje koriste raw redove. Direktno menjanje
`"Tables"` u `"/Tables"` u tim podacima moglo bi pokvariti double-click i druge
akcije. Potreban je mali dekorator pri crtanju, uz neizmenjene raw cells,
cache, node identitete, kopirane vrednosti i SQL nazive. Sam wrapper koji vraca
prefiksirane `Row()` vrednosti nije dovoljan za ocuvanje postojeceg ugovora.

Sirina kolone mora uzeti u obzir prikazani prefiks, a folder metadata ostati uz
isti red posle sortiranja i refresh-a. Ostali gridovi bez folder metadata, druge
teme i originalni MC zadrzavaju postojeci izgled. Buduce provere treba da obuhvate
folder sa slash-om, property bez slash-a, property cija je vrednost `"Folder"`,
navigaciju/double-click i promenu teme bez nove database runde.

Status: opcija i bezbedan prikaz su dokumentovani kao predlog; jos nema novih
palette polja, folder metadata ili prefiksiranja redova u izvornom kodu.

### Otvorena prilagodjavanja, jos bez implementacije

| Predlog | Status / ogranicenje |
|---|---|
| Obicna OE selekcija `#3A96DD` / `#0C0C0C` | Nije menjana; zajednicki `mcSkin` trenutno koristi zaseban Default par. Ne sme promeniti MC. |
| Belo-sivi TreeView okvir / aktivni naslovi preko `BorderActive = #CCCCCC` | Nije menjano; isto polje boji druge aktivne okvire, title blokove i scrollbar thumb. Tree-only izmena zahteva zasebnu ulogu. |
| Yellow `#F9F1A5` i white `#F2F2F2` | Samo screenshot ciljevi; Retro zadrzava postojece vrednosti. |
| Blazi `BrightCyan = #61DDDD` | Novi kandidat; provereni panel/chart-section kontrasti, jos bez implementacije. |
| Diskretniji `RowShade = #0034CE` | Novi kandidat; zebra ostaje ukljucena, jos bez implementacije. |
| Grid bez zebra redova | Razmotreno: `RowShade = Blue = #0037DA`, samo za Retro. Jos bez implementacije. |
| Linija ispod grid heading-a | Razmotreno: palette maskiranje menja i druge separatore; izolovano uklanjanje zahteva malu widget opciju. Jos bez implementacije. |
| Kontinuirani vertikalni grid separator `│` | Mala Retro-only glyph opcija za tri DataGrid mesta; ostale teme zadrzavaju ASCII bar. Jos bez implementacije. |
| Bela aktivna menu traka i beli popup/submenu tekst | Slabiji MC-like kontrast prihvacen za Retro u 13:26; predlozene zasebne palette uloge, jos bez implementacije. |
| Slash ispred Details foldera, bez slash-a ispred properties | Predlog `FolderPrefix`, Retro `"/"`, druge teme prazno; display-only folder metadata, bez novih SELECT-a. Jos bez implementacije. |
| Novi `mc-tango` preset | Nije dodat; originalni Tango izgled vec ostaje dostupan kao `mc`. |

Za svako naredno prilagodjavanje dopisati datum, konkretno polje, HEX pre/posle,
razlog i rezultat screenshot/kontrast provere. Ne prepisivati prethodne korake:
ovaj dnevnik razlikuje primenjene vrednosti, vracene eksperimente i otvorene predloge.

## Prvo screenshot poredjenje

Boje su izmerene iz dostavljene slike, odvojeno za levi goSSMS i desni MC
prozor. Prikazane su dominantne pune boje, ne antialiasing nijanse na
ivicama slova. Slika ima 2518 x 1460 piksela.

| Element | goSSMS `mc` | MC na screenshot-u | Vizuelna razlika |
|---|---|---|---|
| Panel | `#3465A4` | `#0037DA` | goSSMS je priguseno plav; MC intenzivnije plav |
| Meni / osnovna cyan selekcija | `#06989A` | `#3A96DD` | goSSMS je zelenkasti teal; MC svetloplav |
| Obican tekst i okvir | `#D3D7CF` | `#CCCCCC` | Mala razlika, goSSMS ima blago zelenkastu sivu |
| Naglaseni cyan elementi | `#34E2E2` | Nije jedna zajednicka vrednost za sve uloge | goSSMS ima izrazito svetao cyan |
| Alternativni grid redovi | `#2E5B96` | Panel ostaje `#0037DA` | goSSMS ima zebra redove; prikazani MC panel nema |
| Obicna OE selekcija | Bela na `#007ACC` | Crna na `#3A96DD` u file panelu | Razlikuju se i pozadina i foreground |

Pored palete, dva panela imaju razlicitu semantiku. MC boji fajlove prema
tipu, a goSSMS objekte i stanje baze. Zute/zelene nazive fajlova zato ne treba
preslikavati na sve SQL objekte samo radi vizuelnog podudaranja.

Desne vrednosti podsecaju na Windows Terminal Campbell/ANSI paletu. Stvarna
terminalska konfiguracija nije procitana; naziv terminalske palete zato nije
potvrdjen. Lokalni standardni MC skin je procitan i analiziran ispod.

## Provera lokalnog Midnight Commander default skin-a

Procitan je korisnikov fajl:
`C:\Program Files (x86)\Midnight Commander\share\skins\default.ini`.

**Skin odredjuje uloge i imenovane boje, ali ne njihove RGB nijanse.**
Par ima redosled foreground; background. Za tacne RGB vrednosti imenovanih
boja potrebna je i paleta terminala. Screenshot potvrdjuje nekoliko glavnih
vrednosti, ali ne sve boje koje se vide tek u dijalozima ili drugim stanjima.

| MC uloga / stanje | Tekst | Pozadina |
|---|---|---|
| Obican panel, editor i viewer | `lightgray` | `blue` |
| Selekcija | `black` | `cyan` |
| Oznacen objekat | `yellow` | `blue` |
| Oznacen i selektovan objekat | `yellow` | `cyan` |
| Header | `yellow` | `blue` |
| Input i fokusirani dialog element | `black` | `cyan` |
| Obican dialog | `black` | `lightgray` |
| Naslov / hotkey u dialogu | `blue` | `lightgray` |
| Disabled dialog element | `gray` | `lightgray` |
| Obican meni | `white` | `cyan` |
| Inaktivan meni | `black` | `cyan` |
| Selektovan meni | `white` | `black` |
| Status bar i buttonbar label | `black` | `cyan` |
| Error povrsina | `white` | `red` |

Skin ukupno koristi 15 razlicitih imena:
`black`, `blue`, `green`, `cyan`, `red`, `brown`, `lightgray`, `gray`,
`brightblue`, `brightgreen`, `brightcyan`, `brightred`, `brightmagenta`,
`yellow`, `white`. Postojeci tuikit MC color-set vec ima svih 15;
za ove osnovne boje nije potrebna nova widget ili palette infrastruktura.

File-highlight boje dodatno razlikuju direktorijume, executables, dokumente
i druge tipove fajlova. To nije zahtev da SQL objekti dobiju iste file-type
boje. Skin tako moze da odredi referentne parove, ali ne i mapiranje svake
goSSMS semanticke uloge.

Takodje ne definise goSSMS zebra shade i posebne current/selected tree parove.
Te uloge postoje dodatno u tuikit-u i zahtevaju zasebnu odluku. Neke dialog
i menu boje su namerno prilagodjene kontrastu; ne treba ih slepo zameniti
MC parovima ako bi tekst postao slabije citljiv.

Zakljucak iz fajla: mozemo sastaviti potpun spisak osnovnih imenovanih boja
i njihovih MC uloga. Za potpuni numericki RGB spisak treba dopuniti analizu
stvarnom terminalskom paletom, umesto pretpostavljanja svih Campbell vrednosti.

## Trenutna implementacija i konfigurabilnost

### goSSMS settings

`Config` cuva samo izbor gotove teme u `Theme`, sa JSON kljucem `theme`.
Tools > Options bira tu vrednost. Za `mc`, `applyColorTheme` aktivira nepromenjenu
`theme.MC`; za `mc - retro` aktivira prilagodjenu `theme.MCRetro` i osvezava ekran.
Sacuvane vrednosti ostaju iste: `ThemeMCRetro = 2`, `ThemeMC = 3`.

Nema settingsa za panel background, menu cyan, tekst, okvir, zebra redove ili
OE selection foreground/background. Dodavanje proizvoljnih HEX polja u
config fajl zato sada nece podesiti te boje.

### Nepromenjena Tuikit MC referenca

`MC` se pravi preko `mcSkin(tangoColors)`. To je Tango skup:
plava `#3465A4`, cyan `#06989A`, light gray `#D3D7CF`.

MC paleta koristi fiksne RGB vrednosti, a ne ANSI indekse. U normalnom
true-color rezimu promena Windows Terminal color scheme zato ne remapira
ove goSSMS boje. Forsiranje rezima sa manje boja nije provereno i nije
preporuceno kao resenje: moze uticati na druge UI boje i dimovanje.

Fiksni RGB je nameran: komentar u paleti navodi predvidljivost medju
terminalima i RGB mesanje koje koristi dimovanje.

`MCRetro` ostaje `mcSkin(vgaColors)`, ali sest vrednosti tog color-seta sada prati
gornji dnevnik. Naziv `vgaColors` ostaje postojeci interni naziv; komentar vise ne tvrdi
da je ceo skup neizmenjena VGA paleta. Oba preseta i dalje koriste isti RGB mehanizam.

## Novo poredjenje lokalnog binary-ja

Druga slika ima 2553 x 1415 piksela; MC je levo, goSSMS desno. Ponovno
merenje potvrdjuje panel `#0037DA` naspram `#3465A4`, meni/selekciju
`#3A96DD` naspram `#06989A`, i obican tekst/okvir `#CCCCCC` naspram
`#D3D7CF`. goSSMS OE selekcija i dalje koristi `#007ACC` sa belim tekstom.
To nije posledica starog binary-ja: tek buildovana lokalna MC tema ima
upravo definisane Tango boje.

Za najvece vizuelno priblizavanje nisu potrebni novi renderer ili layout. Sledeca
tabela cuva prvobitne ciljeve iz MC screenshot analize; navedene stare nijanse su
Tango referenca, ne prethodne Retro vrednosti. Ciljevi se sada primenjuju samo na
`mc - retro`; njene stvarne pre/posle vrednosti navedene su u dnevniku iznad.

| Prioritet | MC palette polja | Cilj sa slike / posledica |
|---|---|---|
| 1 | `Background`, `PanelBg`, `EditorBg`, `GridHeader`, `Splitter` | Intenzivna plava `#0037DA` umesto `#3465A4` |
| 2 | `MenuBar`, `StatusBar`, `GridSelected`, `TreeSelected`, `InputBg`, `ButtonActive` | Svetloplava cyan `#3A96DD` umesto teal `#06989A` |
| 3 | `Text`, `Border`, `GridBorder` | Neutralna siva `#CCCCCC` umesto `#D3D7CF` |
| 4 | `MenuText`, `MenuTextDim`, `MenuTextHighlight`, `StatusBarText`, `SelectedText`, `InputFg`, `ButtonActiveText` | Tamni tekst `#0C0C0C` na svetloplavim povrsinama |
| 5 | `TreeSelectedBg`, `TreeSelectedText` | Posebno uskladiti obicnu OE selekciju: `#3A96DD` / `#0C0C0C` |
| Opcionalno | `GridRowAlt` | Izjednaciti sa `PanelBg` ako se zeli MC panel bez zebra redova |

Prioriteti 1-4 sada su primenjeni na Retro kroz osnovne color-set vrednosti.
Prioritet 5 i opcionalno ukidanje zebra redova nisu implementirani. To nisu novi
korisnicki settings. Nije preporuceno menjati sva polja odjednom bez kontrastne provere.
Posebne `TreeCurrentSelectedBg` / `TreeCurrentSelectedText` uloge treba zadrzati
razlikovanim od obicne selekcije; njihova semantika nije isto sto i
selektovan direktorijum u MC file panelu.

### Naslovi, aktivni okviri i scrollbar imaju zajednicku ulogu

Na novoj slici MC-ov aktivni file-panel naslov ima sivu pozadinu, a goSSMS
aktivni tab i Details naslov imaju svetli cyan blok. Postojeci
`StyleTitleActive` koristi `BorderActive` i `SelectedText`. Details
`DrawTitleBar` i aktivni tabovi koriste tu istu funkciju.

Zato bi `BorderActive = #CCCCCC` i tamni `SelectedText` priblizili njihove
naslove MC-u bez nove UI logike. Ali promenili bi i aktivne okvire i
scrollbar thumb, jer dele `BorderActive`. Aktivni i neaktivni okvir bi
postali slicniji: to je odluka o focus vidljivosti, ne samo zamena nijanse.

Sam TreeView box naslov koristi `PanelBg` i `TextHighlight`, ne isti
title-bar stil. Precizno nezavisno podesavanje svih naslova i okvira zato
nije moguce samo menjanjem jedne postojece palette uloge. Za mali zahvat
treba prihvatiti tu razliku, umesto uvodjenja novih title/focus mehanizama.

### Sta ostaviti van ove male promene

Ne menjati strukturu menija, tabove, grid kolone, bojenje SQL object tipova,
tree konektore, ili dodavati MC file-highlight logiku. Zuti headers i beli
highlight tekst mogu se kasnije finije uskladiti sa izmerenim `#F9F1A5`
i `#F2F2F2`, ali panel/cyan/selekcija daju veci pocetni vizuelni efekat.

Postojeci goSSMS Options i dalje nema HEX/RGB kontrole. Ako "settings"
znaci vec postojeci config fajl, nista od ovih pojedinacnih nijansi nije
trenutno podesivo. Ako znaci centralizovane palette vrednosti u
`theme\palette.go`, glavne razlike mogu se adresirati tamo uz rebuild.

## Opcije, od najmanjeg zahvata

### A. Samo postojeci MC settings

Postojeci settings mogu da izaberu `mc` ili `mc - retro`, ali ne mogu da menjaju njihove
pojedinacne boje. Promena terminalske palete ne resava ovaj problem u
normalnom true-color rezimu. Precizno podudaranje samo kroz settings
zato trenutno nije dostupno.

### B. Mali, centralizovan palette-only zahvat

Ovo je odabrani pristup: podesavanje odgovarajucih `MCRetro` RGB vrednosti u tuikit-u
i rebuild. Originalni `MC` se ne menja.

Prvobitni prioriteti i dalje vode naredna prilagodjavanja:

1. Plave panel/editor/header pozadine prema `#0037DA`.
2. Meni i cyan uloge prema `#3A96DD`, sa odgovarajucim tamnim tekstom.
3. Obican tekst i okvir prema `#CCCCCC`.
4. Posebne OE selection uloge, ako se zeli MC-ov black-on-cyan izgled.
5. Odluka da li zadrzati zebra redove ili ih izjednaciti sa panelom.

To je promena vrednosti boja, ne widget arhitekture. Ipak, nije dovoljno
promeniti samo jednu `Blue` i jednu `Cyan` vrednost: postoje izvedene
nijanse i zasebne tree-selection uloge.

Postojeci `MC` i `MCRetro` su javne tuikit palete. Korisnik je izabrao da `MC` ostane
originalna, a da se izgled menja samo za korisnike `MCRetro`. Nema novog preseta niti
preimenovanja: buduce uskladjivanje ostaje na postojecoj `mc - retro` temi.

### C. Custom boje kroz config

Omogucilo bi settings-only podesavanje ubuduce, ali bi sada zahtevalo novu
config strukturu, parsiranje/validaciju boja, primenu override-a i testove.
Color picker ili editor u Options bio bi jos dodatnog posla.

Ovo je znatno sire od menjanja nijansi jednog postojeceg preseta. Nije prvi
izbor ako je cilj mali zahvat bez velikih promena.

## Uslovi za eventualnu kasniju promenu

- Menjati samo postojecu `MCRetro` paletu; `MC` i druge teme ostaju nepromenjene.
- Tretirati foreground i background kao par, ne nezavisne vrednosti.
- Posebno proveriti selected/current/disabled tree redove, grid header,
  menije, dijaloge i chart heading-e.
- Ne menjati OE selection uloge kroz zajednicku grid-selection boju:
  trenutno su namerno nezavisne.
- Ne ukidati zebra redove niti kontrastne razlike bez posebne odluke.
- Sacuvati RGB dimovanje i proveriti postojece tuikit contrast testove.
- Namerno slabiji Retro menu kontrast proveravati kao odobreni MC-like zahtev,
  bez globalnog snizavanja granica za ostale stilove ili druge teme.
- Posle palette-only promene uporediti stvarni binary sa screenshot-om;
  sama uspesna kompilacija ne potvrduje vizuelni rezultat.

## Provereni izvori

- goSSMS `internal\config\config.go:156-182,355-360`:
  izbor tema i jedino persistent theme polje.
- goSSMS `internal\tui\options_dialog.go:311-325`:
  izbor konkretne palete i repaint.
- Tuikit `theme\palette.go:276-291,317-343`:
  RGB obrazlozenje, Tango skup i deklaracija MC palete.
- Tuikit `theme\palette.go:293-315,345-346`:
  sest prilagodjenih Retro RGB vrednosti i deklaracija MCRetro palete.
- Tuikit `theme\palette.go:355-448`:
  mapiranje boja na UI uloge, zebra nijansa i posebne tree-selection boje.
- Tuikit `theme\styles.go:69-95,187-189`:
  nezavisni tree i grid selection parovi.
- Tuikit `theme\styles.go:19-60`, `layout\title_bar.go:28-43`,
  `controls\treeview.go:442-465`, i goSSMS
  `internal\tui\detail_browser.go:421-422`:
  zajednicke active-title/border/thumb uloge i zaseban TreeView box naslov.
- Dostavljeni screenshot: merenje dominantnih RGB boja u oba prozora.
- Drugi screenshot: ponovljeno merenje posle lokalnog build-a, MC levo
  i goSSMS desno.
- Lokalni Midnight Commander `share\skins\default.ini`:
  provereni foreground/background parovi i svih 15 imenovanih boja.

**Implementirano: sest RGB promena samo u MC Retro paleti. MC je vracena bez promena.**
