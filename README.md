# Vasculum: Adala alternative in Go, with source code

**Every label says who gave it, why, and under which guideline.** Vasculum is a self-hosted alternative to Adala, the open-source data labeling agent framework by HumanSignal. Messages, reviews, documents, product lists and pictures come in. Rules, a built-in classifier, a language model and people label them by one written guideline. It is one Go binary with SQLite and works completely without a language model.

![Home page of Vasculum, an open source Adala alternative, with three label slips on one message](docs/screenshots/home.jpg)

## What it does

![Overview of four labelling projects, with bars that show how much people, rules, classifier and model did](docs/screenshots/overview.jpg)

### Label with a number key

Press a number and Enter, and the next item is there. The guideline stands beside it. Two people never get the same item by accident, and a label can be taken back or changed while the old one stays on record.

![Labelling a passenger message with number keys, with the guideline next to it](docs/screenshots/label.jpg)

There are six kinds of label: one, several, an exact number, places in a text, boxes on a picture, and free text with a pattern. An answer that does not fit is refused, whoever gives it.

![Drawing boxes around boats on a harbour picture](docs/screenshots/boxes.jpg)

![Marking ships, ports and times in a deck log](docs/screenshots/place.jpg)

### Doubt goes to a third person

If two people disagree, a person and a machine disagree, or somebody cannot tell, the item waits for a manager. The decision needs a reason. Whoever labelled the item does not decide it, unless the workspace has only one manager or owner.

![Two people and the classifier disagree, and a manager decides with a reason](docs/screenshots/decide.jpg)

### Agreement, honestly measured

You see the plain share of equal answers, Cohen's kappa and Krippendorff's alpha, each with the number of items and a 95 percent range. Only labels given without seeing the others count. If there is too little data, the page says so.

![Agreement, estimated error of the machines and the table of mixed-up labels](docs/screenshots/quality.jpg)

The same measures are on a public page: paste a table and read the result, without an account.

![Public calculator for Cohen's kappa and Krippendorff's alpha](docs/screenshots/calculator.jpg)

### Machines do the easy part

- **Rules** are words and patterns that belong to the guideline.
- **The classifier** is built in. It learns from what your people decided and is tested on items it has not seen.
- **A language model** is asked only if you connect one, only when the first two are not sure, and never beyond the budget.
- **People** get the rest, a random share of what machines could have finished, and every doubt. The most useful items come first, with the reason they were chosen.

You decide which machines may finish an item alone. The random share gives an estimate of how often they are wrong.

![Project sheet with the share of each labeller and the estimated error](docs/screenshots/sheet.jpg)

### It learns only what you accept

Mistakes are grouped, and rules are proposed that would have prevented them. A proposal is tried on one half of the checked items and confirmed on the other. You see what it repairs, what it breaks and what it costs. Then a person accepts it, and authors do not approve their own version unless nobody else could.

![A proposed guideline version with its trials on both halves of the checked set](docs/screenshots/guide.jpg)

![Mistakes in groups and the rule that would have helped](docs/screenshots/learn.jpg)

### Checked answers stay hidden

Managers answer a random set of items. Editors and viewers do not see which items these are, in no page, export or API answer. Checked items and their near duplicates are not used for training or proposals, and never as an example in a request to a model.

![The checked set with its two halves](docs/screenshots/checked.jpg)

### Everything else

- **Guideline versions** with text, examples, rules, a comparison and approval. Every label keeps the number it was given under.
- **Import** of CSV, JSON lines, JPEG and PNG. Broken lines are named, the others are read. Old text encodings are recognised.
- **Personal details**: mail addresses, links, account numbers and long numbers can be replaced before anything is stored.
- **Duplicates** are left out, and near duplicates share a group.
- **Work packages** with a day, an amount per item and an approval. The amount is a record, and nothing is paid out.
- **Pace and quality per person** for managers and owners. Editors see their own line without the checked answers.
- **Drift**: a note when the newest answers differ from those before.
- **Exports**: CSV, JSON lines with every label, and a data sheet. People appear as P1, P2.
- **Signed webhooks** when an item is finished or its answer changes.
- **Deleting an item** removes its text, picture, labels and copies in guidelines from the database, and the classifier is built again without it.

![Export page with the data sheet](docs/screenshots/export.jpg)

![Pace and agreement per person](docs/screenshots/people.jpg)

<img src="docs/screenshots/phone.jpg" alt="Labelling a message on a phone" width="300">

## API example

Create a key under **API keys**. In the demo, project 1 holds passenger messages:

```bash
curl -X POST http://127.0.0.1:8080/api/v1/projects/1/items \
  -H "Authorization: Bearer $API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"text": "The gate at the pier was closed and nobody told us.", "reference": "MAIL-90001", "fields": {"channel": "mail"}}'

curl "http://127.0.0.1:8080/api/v1/projects/1/items?status=done&after=0" \
  -H "Authorization: Bearer $API_KEY"
```

The same text a second time adds no second item. No request can give a label or a checked answer, so every label in the name of a person comes from a person. The page `/docs` has all requests and the check of a webhook signature.

## Plans, team and administration

![Billing page with the plans Envelope, Folder and Cabinet](docs/screenshots/billing.jpg)

![Administration of the whole installation](docs/screenshots/admin.jpg)

## Business features in every workspace

| Area | What is included |
| --- | --- |
| Public site | Home, features, pricing, agreement calculator, about, FAQ, blog, contact, status, API docs, terms, privacy, sitemap |
| Accounts | Sign-up, sign-in, password reset, device list, rate limits |
| Teams | Several workspaces per user, email invitations, seat limits |
| Billing | Plans with enforced limits, invoices, manual payment approval, Stripe Checkout with signed webhooks |
| Support | Ticket threads between customers and staff |
| API | REST API, scoped keys (read-only or read and write), 120 requests a minute per key |
| Data | Search and filters, exports as CSV, JSON lines and Markdown |
| Administration | Users, workspaces, invoices, support desk, messages, blog, email log, audit log, settings |
| Live updates | Notifications over server-sent events |

## Roles

| Role | Access |
| --- | --- |
| Owner | Everything in the workspace, including plan and payments |
| Manager | Team, API keys, model connection, activity log, projects, checked answers, decisions, proposals and trials, packages, receivers, deleting items, figures of every person; approves versions of others |
| Editor | Label, add items, write and submit guideline versions, see their own packages and figures |
| Viewer | Read items and labels, export; no names of labellers, no checked answers |
| Support (platform) | Users and workspaces (read), tickets, contact messages |
| Administrator (platform) | The whole installation |

## Quick start

You need Go 1.27 or newer, or Docker.

```bash
git clone https://github.com/imranbru99/adala-alternative-source-code.git
cd adala-alternative-source-code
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

None is needed. Rules, classifier, people, agreement and trials work without one. If you connect a model, it can label items, answer in the trials of a proposal and suggest wording for the guideline. Any server with an OpenAI-compatible chat endpoint works. In the demo, model labels come from a small word-rule stand-in and are marked as such.

A project has a price per million tokens and a budget. The highest possible price is set aside before a request leaves, so parallel requests cannot pass the budget. If the server stops while a request is out, it is not sent again until a manager says so. An item is data: a text that gives orders can at worst get a wrong label for itself. It cannot label other items or change budget, guideline or rights.

A labelling request holds the guideline, its examples and the item. A request for wording holds the guideline and some mistakes with their final answers. Its paragraph lands in a draft, and one that repeats eight words in a row from an item is refused. Neither holds checked answers or names of people.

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
internal/app         projects, items, labels, guidelines, trials, exports, webhooks, demo
internal/scheme      kinds of label, answers and rules
internal/agree       agreement measures, ranges and comparisons
internal/learn       classifier, usefulness and proposed rules
internal/intake      files, pictures, duplicates and personal details
web                  templates, styles, scripts
```

Run the checks with `go vet ./... && go test ./...`.

## Known limits

- It is not a Python framework and has no plug-in system. Audio, video, polygons and relations between places are not supported.
- The classifier counts words. It handles one or several labels on text, not numbers, places, boxes or free text, and it knows nothing beyond your items. Pictures are labelled by people only.
- Replacing personal details covers mail addresses, links, account numbers and long numbers. Names and street addresses are not recognised.
- The estimate of machine errors compares with the final answers of people, who can be wrong too. Small checked sets give wide ranges, and each use of the second half makes it a little less independent.
- Near duplicates are found by similar wording. A text with the same meaning in other words is a new item.
- Managers and owners can export the checked answers. Whoever gets that file knows them.
- Whoever runs the server can read the database.
- The connection to a language model was tested with a stand-in server, not with a commercial provider. Mail delivery and card payment were not tested against real services. The pages were checked in Chrome on Linux only, not with a screen reader or on real phones.
- A file with 20,000 short lines was read in the release checks. There was no test with many people at the same time.
- One server process per database. SQLite suits small and medium teams, not multi-server clusters.
- Paid plans last one month and are renewed by a new payment. There is no automatic card renewal.
- The Docker files are provided as a starting point and were not run in the release checks.
- Stripe and email need your own accounts and keys. Test them before launch.
- The terms and privacy pages are templates and need legal review.

## License

[MIT](LICENSE)

## Relation to Adala

Vasculum is independent software and is not affiliated with or endorsed by HumanSignal. Adala is an open-source Python framework by HumanSignal, the company behind Label Studio, for agents that learn labelling skills from ground truth and feedback. Vasculum is a finished web application and not a Python library, and it does not read Adala projects. Names belong to their owners. No code, text or design of the original was used.

## Contact

Built and maintained by **Imran Ahmed**. For custom development, installation, integrations or a tailored version of this project:

- Contact: https://imrandev.bd/contact
- Website: https://imrandev.bd
- GitHub: https://github.com/imranbru99
