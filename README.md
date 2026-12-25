<p align="center"><img src="web/static/icon.svg" width="72" alt="Wayleave logo"></p>
<h1 align="center">Wayleave: Fellou alternative in Go</h1>
<p align="center">Show the way through a website once and collect the table again and again.<br>Full source code: point-and-click rules, scheduled runs, evidence for every cell, review, exports, billing, support desk and admin.</p>

<p align="center"><img src="docs/screenshots/draw.jpg" width="860" alt="Drawing a route: a page copy with marked prices next to the proposed column"></p>

Fellou is a browser that carries out work on websites. Wayleave is a self-hosted web application for one part of that: repeatable routes through public pages that end in a table you can check. It is not a browser and does not act on websites for you.

## What it does

**You show it once**

- Open a public address and click a name or a price on a harmless copy of the page. Wayleave proposes a rule, marks everything it finds and says how many
- Follow the link of each entry, go on to the next pages up to a limit, and end at a condition
- Take text, links, picture addresses, numbers and dates. `1.234,56 €` and `1,234.56` become the same number, `4. März 2027` becomes `2027-03-04`. A value with two meanings is marked
- Keep only entries that match conditions, and join columns from your own CSV list
- A map shows the whole route

**It goes again**

- By hand, through the API, or every six hours, day, weekday, week or month
- Pause and go on at any time. After a restart a run continues where it was. No page is counted twice
- Each run is compared with the table that counts: new, changed with the old value, unchanged, gone

**You can trust the table**

- Every cell remembers its page, the time, the place and the words that stood there. One click shows it on the stored copy
- When a rule finds nothing, the run says “the page has changed”. The earlier table keeps counting, and one new example repairs the route without another visit
- A person accepts each table. You may allow small changes without warnings to pass by themselves

**It goes where you need it**

- CSV and JSON, an address with a key for spreadsheets, a signed web request for each accepted table, and a REST API
- Text that starts like a formula is made harmless in CSV
- Templates share the steps with the team, never the addresses, values, keys or lists

**It behaves like a guest**

- One request at a time for each site across all workspaces, with a pause, a daily limit and respect for `robots.txt`, `Crawl-delay` and `Retry-After`
- An honest name in each request, with the contact address that the administrator enters. The page `/bot` explains the program to site owners
- No sign-in, no forms, no purchases, no captcha solving, no disguise
- Private and local addresses are blocked, also behind redirects and changing DNS answers

**Without a language model** all of this works. Only proposals from a sentence need one.

## Screenshots

| The route | The review |
| --- | --- |
| ![Map of a route and the table that counts](docs/screenshots/route.jpg) | ![New, changed and old values before a person accepts](docs/screenshots/review.jpg) |

| Evidence for a cell | The page has changed |
| --- | --- |
| ![A value with its page, time and place](docs/screenshots/evidence.jpg) | ![A broken route that keeps its last good table](docs/screenshots/changed.jpg) |

| Public site | On the phone |
| --- | --- |
| ![Home page](docs/screenshots/home.jpg) | <img src="docs/screenshots/phone.jpg" width="230" alt="A route on a phone"> |

The shop, the event house and the harbour in the demo are invented. They live inside the program, so you can practise without visiting a real site.

## What it does not do

- **Pages that build themselves with JavaScript** are recognised and named, but not read. There is no hidden browser.
- Pages behind a sign-in are out of reach.
- robots.txt can only be set aside by the owner of a workspace, for a site that they confirm to be their own. This is logged and shown with every page.
- The terms of a site, copyright and the protection of personal data are your responsibility. Wayleave asks for a confirmation for each route and warns when a column looks like e-mail addresses or phone numbers.

## API example

```bash
# the accepted table of route 1, with the source of each value
curl "http://127.0.0.1:8080/api/v1/routes/1/table?evidence=1" \
  -H "Authorization: Bearer $API_KEY"

# start the route
curl -X POST http://127.0.0.1:8080/api/v1/routes/1/run \
  -H "Authorization: Bearer $API_KEY"
```

The page `/docs` in the app describes the other requests and how to check a signature.

## Business features in every workspace

| Area | What is included |
| --- | --- |
| Public site | Home, features, pricing, about, FAQ, blog, contact, status, API docs, terms, privacy, sitemap |
| Accounts | Sign-up, sign-in, password reset, device list, rate limits |
| Teams | Several workspaces per user, email invitations, seat limits |
| Billing | Plans with enforced limits, invoices, manual payment approval, Stripe Checkout with signed webhooks |
| Support | Ticket threads between customers and staff |
| API | REST API, scoped keys (read-only or read and write), 120 requests a minute per key |
| Data | Search and CSV export for own lists and site rules, CSV and JSON for every table |
| Administration | Users, workspaces, invoices, support desk, messages, blog, email log, audit log, settings |
| Live updates | Notifications over server-sent events |

## Roles

| Role | Access |
| --- | --- |
| Owner | Everything in the workspace, including plan and payments |
| Manager | Team, API keys, model connection, activity log, all modules |
| Editor | Draw, change, start and review routes; own lists, site rules and templates |
| Viewer | See routes, tables and evidence; export |
| Support (platform) | Users and workspaces (read), tickets, contact messages |
| Administrator (platform) | The whole installation |

## Quick start

You need Go 1.27 or newer, or Docker.

```bash
git clone https://github.com/imranbru99/fellou-ai-alternative-source-code.git
cd fellou-ai-alternative-source-code
go run . -demo
```

Open http://127.0.0.1:8080 and sign in with `owner@demo.test` and `demo-pass-2026`. The same password works for `admin@`, `support@`, `manager@`, `editor@` and `viewer@demo.test`. The `-demo` flag is for local testing only.

### Production

```bash
cp .env.example .env
# set BASE_URL, ADMIN_EMAIL and ADMIN_PASSWORD in .env
docker compose up -d --build
```

Put a reverse proxy with HTTPS in front of port 8080 and set `TRUST_PROXY=true` in `.env`, so that limits count each visitor and not the proxy. The proxy has to add the visitor's address to `X-Forwarded-For`, and port 8080 should be reachable only through it. Back up the `data` volume: it holds the database and the encryption key.

## Connecting a language model

A model is optional and has one job: it turns a sentence such as “name and price of each article” into proposed steps. It receives your sentence and the numbered text of the open page, and answers only with column names and the numbers of example places. The rules are worked out by the same code that is used for your clicks, and nothing becomes part of the route until you accept it. Instructions hidden in a page therefore cannot add an address or a step. Any endpoint in the OpenAI format works, hosted or on your own computer.

## Before you visit real sites

Sign in as administrator, open **Visiting rules** and enter a contact address for site owners. There you also set the pause, the daily limit and sites that nobody may visit. To read pages inside your own network, list them in `PRIVATE_SITES`, for example `intranet:8080`.

Set it for the whole server with `LLM_BASE_URL`, `LLM_API_KEY` and `LLM_MODEL`, or per workspace under **Settings**. Keys are stored encrypted with AES-GCM.

To let workspaces use a model on a private address, set `ALLOW_PRIVATE_NETWORK=true`. It is off by default so that users cannot reach your internal network.

## Technology

- Go with the standard library HTTP server, router and templates
- SQLite in WAL mode through a pure Go driver, so there is no CGO and no separate database
- Server-rendered pages with a small amount of plain JavaScript, no front-end build step
- One binary with every template and asset embedded
- PBKDF2 password hashing, cross-origin request protection, content security policy, private-address blocking for outgoing requests

```
main.go              start-up and shutdown
internal/platform    accounts, roles, billing, support, administration, module engine
internal/agent       model client and network safety
internal/app         product modules
web                  templates, styles, scripts
```

Run the checks with `go vet ./... && go test ./...`.

## Known limits

- One server process per database. SQLite suits small and medium teams, not multi-server clusters.
- Paid plans last one month and are renewed by a new payment. There is no automatic card renewal.
- The Docker files are provided as a starting point and were not run in the release checks.
- Stripe and email need your own accounts and keys. Test them with your credentials before launch.
- The terms and privacy pages are templates and need legal review.

## License

[MIT](LICENSE)

## Independent project

Wayleave is an original implementation. It is not affiliated with, endorsed by or derived from Fellou or its makers. The name is used only to describe what this project is an alternative to.

## Contact

Built and maintained by **Imran Ahmed**. For custom development, installation, integrations or a tailored version of this project:

- Contact: https://imrandev.bd/contact
- Website: https://imrandev.bd
- GitHub: https://github.com/imranbru99
