# Drevo

Локальный Git-шаблон для ведения родословной на **Go + SolidJS**: один бинарь без Python/БД, интерактивный оффлайн-сайт (`file://` или `drevo serve`), валидатор данных, экспорт/импорт GEDCOM 5.5.1 и встроенный скилл для ИИ-агентов.

![Экран «Семья»](docs/screenshots/family.png)

<details>
<summary>Ещё скриншоты: радиальное древо, линия времени и карта миграций</summary>

### Радиальное древо (боковая родня, пунктирные гипотезы, крёстные и свойственники)
![Радиальное древо](docs/screenshots/tree.png)

### Линия времени (годы жизни и скобки родитель–ребёнок)
![Линия времени](docs/screenshots/time.png)

### Карта миграций (работает даже оффлайн + проигрывание по годам)
![Карта миграций](docs/screenshots/places.png)

</details>

---

## Зачем `drevo`

- **Один Go-бинарь + SolidJS SPA (`//go:embed`):** не нужны Python, venv, БД или сторонние облака. Вся родословная — обычные YAML-файлы и ваши сканы в Git.
- **Два режима просмотра из одного кода:**
  - `drevo serve` — локальный сервер `http://127.0.0.1:8080` (живой `/api/archive`, правки YAML видны сразу после обновления страницы);
  - `drevo build` — автономный оффлайн `site/index.html`, который открывается двойным кликом прямо с диска (`file://`).
- **5 интерактивных режимов (SolidJS + D3 + MapLibre):** «Семья» (пирамида поколений), «Древо» (радиальный веер с боковыми ореолами и островками), «Время» (таймлайн жизни), «Места» (карта с проигрыванием по годам) и «Документы» (галерея сканов и письма).
- **Факты отдельно от гипотез:** кандидаты и гипотезы (`status: candidate` / `hypothesis`) автоматически рисуются пунктиром и полыми узлами.
- **Безопасная публикация (`--public`):** одной командой маскирует живых родственников (правило 110 лет + `privacy: restricted`) и скрывает архивные сканы с `redistributable: false` (оставляя шифр и ссылку на первоисточник).
- **GEDCOM 5.5.1 + ZIP-бэкап:** двусторонний экспорт и импорт (`drevo import`) + переносимый ZIP до 50 МБ из Git HEAD (`drevo zip`).
- **Встроенный ИИ-скилл:** [`.agents/skills/genealogy-research/`](.agents/skills/genealogy-research/SKILL.md) учит агента (Claude Code, Codex, Cursor, Antigravity и др.) схеме архива, методике доказательности (GPS / Mills), карте архивов и **кодексу бережной работы с архивами без нарушения ToS**.

---

## Быстрый старт

> **Рекомендация по приватности:** нажмите **Use this template** на GitHub и создайте **Private repository**, чтобы личные данные живых родственников и семейные фото оставались только у вас.

### 1. Соберите бинарь `drevo` (Go 1.24+ и Node 20+ для пересборки UI)

Если UI уже собран в `internal/webui/dist/index.html`, достаточно одного **Go 1.24+**:
```bash
make build-bin
```
Для полной пересборки фронтенда SolidJS + бинаря + оффлайн-сайта:
```bash
cd web && npm install && cd ..
make build
```

### 2. Посмотрите демо-семью (84 персоны, 8 поколений, 18 гипотез)

**Вариант 1 — локальный сервер (рекомендуется во время работы):**
```bash
./bin/drevo serve
# Откройте http://127.0.0.1:8080
```

**Вариант 2 — оффлайн-файл без сервера:**
```bash
./bin/drevo build
# Откройте site/index.html двойным кликом в браузере
```

### 3. Переведите шаблон на свою семью

**Способ А — начать с чистого листа (интерактивный мастер):**
```bash
./bin/drevo init
```
Мастер спросит ФИО пробанда, название архива и ветви, очистит демо-данные и создаст стартовую карточку.

**Способ Б — импортировать готовое дерево из GEDCOM (Familio, Древо Жизни, MyHeritage, Geni):**
```bash
./bin/drevo import path/to/your-tree.ged --clear-demo
./bin/drevo check
./bin/drevo build
```
Скрипт разложит персон по `people/<фамилия>/<id>/data.yaml`, восстановит связи, автоматически выставит `privacy: restricted` живым и обновит `archive.yaml`.

---

## Команды CLI

```bash
drevo serve  [--addr 127.0.0.1:8080] [--public] [--bloodline]  # локальный сервер SolidJS
drevo build  [--public] [--bloodline] [--gedcom-only]          # оффлайн site/index.html + family.ged
drevo check                                                    # схема, связи, SHA-256, хронология, 110 лет
drevo init   [--non-interactive --name "..." --branches "..."] # мастер очистки демо под себя
drevo import <file.ged> [--clear-demo] [--proband-name "..."]  # импорт GEDCOM 5.5.1 -> people/
drevo zip    [--out family-archive.zip]                        # ZIP-бэкап (< 50 МБ) из Git HEAD
drevo stats                                                    # статистика по карточкам и статусам
drevo find   <запрос...>                                       # поиск по ФИО/вариантам/ID (учитывает е/ё)
drevo show   <id>                                              # показать YAML-карточку
```

Также доступны цели `Makefile`: `make build`, `make serve`, `make check`, `make build-public`, `make test`, `make hooks`.

---

## Структура репозитория

```text
cmd/drevo/main.go            # Точка входа единого Go CLI и сервера
internal/
  ├── archive/               # Загрузчик YAML, валидатор, SiteData, GEDCOM 5.5.1, init, ZIP
  ├── httpapi/               # stdlib net/http роутер (/api/archive, /files/*, /family.ged + SPA)
  └── webui/                 # //go:embed all:dist (встроенный бандл SolidJS)
web/                         # Фронтенд на SolidJS + TypeScript + Vite + D3 + MapLibre
  └── src/
      ├── App.tsx            # Состояние, тема (Бумага / Графит), навигация, легенда
      ├── graph.ts           # Построение иерархии, боковой родни и таймлайна
      └── components/        # StageCanvas, RecordsView, PersonDrawer, GroupsDrawer, SearchDrawer
archive.yaml                 # Паспорт архива: пробанд, ветки и цвета, группы, письма
schema.yaml                  # Формальная схема карточек
people/<фамилия>/<id>/       # Person-Bundle: data.yaml + docs/
unclassified/index.yaml      # Зацепки и общие карты до доказательства родства
.agents/skills/genealogy-research/
  ├── SKILL.md               # Методика исследования для ИИ-агентов
  └── references/
      ├── archives-catalog.md          # Карта онлайн- и офлайн-архивов
      ├── archives-index.yaml          # Машиночитаемый путеводитель архивов и фондов
      ├── archive-etiquette-and-tos.md # Кодекс бережной работы с архивами и ToS
      └── letter-templates.md          # Шаблоны писем в ЗАГС и архивы
```

### Минимальная карточка `data.yaml`

Для старта достаточно нескольких строк — остальные поля (`birth`, `death`, `docs`, `claims`, `notes`, координаты `lat`/`lon`) добавляются по мере исследования, а раскладка дерева (`tree_parent`) выводится автоматически из `relations`:

```yaml
id: ivanov-petr-1895
name:
  full: Иванов Пётр Сергеевич
sex: M
living: deceased
bloodline:
  scope: direct
  branch: ivanov
status: confirmed
birth:
  year: 1895
  place: г. Воронеж
relations:
  children: [ivanov-sergey-1922]
```

---

## Работа с ИИ-агентом и бережное отношение к архивам

Откройте репозиторий в Claude Code, Codex, Cursor, Antigravity или другом агенте с поддержкой `AGENTS.md` / `SKILL.md`:
- Агент знает схему `data.yaml`, стандарты доказательности (GPS / Mills), пересчёт юлианского календаря и протокол отрицательных проверок (`positive_control`).
- В [`references/archives-index.yaml`](.agents/skills/genealogy-research/references/archives-index.yaml) и [`references/archives-catalog.md`](.agents/skills/genealogy-research/references/archives-catalog.md) собраны открытые ориентиры по федеральным и региональным архивам РФ, Украины, Польши (AGAD), Беларуси, Прибалтики и Казахстана.
- В [`references/archive-etiquette-and-tos.md`](.agents/skills/genealogy-research/references/archive-etiquette-and-tos.md) зафиксированы жёсткие правила для агентов: **не обходить капчи и авторизацию, не скрапить дела целиком, беречь серверы госархивов, не рехостить чужие сканы в открытый доступ и не рассылать письма/сообщения без проверки человеком**.

## Лицензия

[Apache-2.0](LICENSE) — свободно используйте, адаптируйте и делитесь с другими исследователями. Приветствуются PR с дополнениями в `archives-index.yaml` по вашим регионам.
