# SeeAlso

**Team documentation that knows when it's out of date.** SeeAlso links your pages to the code and services they describe, so people and AI agents can see which docs a change affects before it ships.

Write pages together in a live editor, and turn complicated choices into decision trees that readers click through. Every page is Markdown in a git repository, and you host it yourself.

> **An ongoing project.** SeeAlso aims to improve how teams document and build software together, in a way that works well with AI-driven development. It is usable today and still changing: see [where it is going](#where-it-is-going) and the [known limits](#known-limits).

![A page about the billing service, marked because the code it describes has changed. It shows the commit that changed it and the two pages that depend on it.](docs/images/out-of-date.png)

[Run it](#run-it) · [Deploy](#deploy) · [All features in detail](docs/features.md) · [Known limits](#known-limits)

## Problems it solves

| The problem | What SeeAlso does |
|:--|:--|
| **Docs go stale and nobody notices.** The code changed last sprint; the page about it did not. | A page lists the code it describes. When a push changes that code, the page is marked, with the commits it has not caught up with. |
| **Nobody knows who depends on what.** Who uses this event? Which test plan covers this API? | Pages record the APIs and events a service provides and uses, and link both sides together. |
| **Broken docs and contracts are found after release.** | A comment on each pull request lists the pages and the dependent services it may affect, before it is merged. |
| **AI agents change code without context**, or fill their context reading everything. | Agents ask for the pages about the files they will change, choose by summary, and read only the sections they need. |
| **The truth lives in two places.** Product and QA use a wiki; engineers keep Markdown in their repositories. | One set of pages, with a rich editor for some and git for others. |
| **Writing docs together is slow.** People wait their turn, or merge copies by hand. | Several people edit the same page at once and see each other type. |
| **Complicated decisions get lost in long pages**, and so do an agent's findings. | A decision tree takes readers through the choices one step at a time, with what each one changes, what could break and how hard it is. |
| **Important pages change without approval.** | Folders can require a reviewer. The rule holds in the browser, for git pushes and for agents. |

## Highlights

### Build docs together, live

Open a page in the rich editor and write it with your team at the same time. Everyone sees the others' cursors and words as they are typed, with no waiting for a page to be free and no copies to merge later.

![Two people adding to the same release checklist at the same time, with a named cursor for the other person.](docs/images/co-editing.gif)

- **Easy for everyone.** A rich editor for people who don't write Markdown, and a Markdown source editor, one person at a time, for people who do.
- **Nothing gets overwritten.** If someone changes the page elsewhere, with a git push for example, the change is merged into your draft. If both changed the same lines, you choose which to keep.
- **Discuss it in place.** Comment on any passage, @mention a teammate and resolve the thread when it is settled.

### Decision trees: see what a choice costs before you make it

A hard decision usually arrives as a long document, or as a long answer from an AI agent. A decision tree turns it into questions you click through, and shows what each answer means for your project.

![Someone answers three questions about a failed payment, sees the change and the bug that path brings, then opens the whole tree as a flow diagram.](docs/images/decision-tree.gif)

- **Decide with less effort.** You answer one question at a time. The choices you made stay on screen, and you can step back to try another path.
- **Understand what an agent found.** Ask an agent to research a question, and it can write its findings as a tree: the options it found and what each one would take. That is quicker to check than pages of text.
- **See the effect on your project.** Each step lists its consequences, the changes it needs and the bugs it risks. A change or a bug can link to the page, the code or the ticket it is about.
- **Know how hard it will be from where the project is now.** Changes and bugs are rated by difficulty and by impact, meaning how much of the code they touch. An agent can check those ratings against your code as it is today, and tell you what is already done.
- **Compare paths.** Each path adds up what there is to fix, by difficulty and by impact.
- **Read it your way.** Walk through it step by step, see the whole tree as a flow diagram, or scan the outline.
- **Act on the result.** Copy the path you took into a ticket, or hand it to an agent to investigate.

A tree is a block of plain text in the page, so it has a history and is reviewed like everything else. A small one looks like this:

````markdown
```decision-tree
title: A payment failed. What should we do?
start: when
steps:
  when:
    title: Should we retry automatically?
    options:
      - label: Yes, retry up to 3 times
        to: retry
      - label: No, ask the customer
        to: ask
  retry:
    title: Retry with a delay
    consequences:
      - Most short outages fix themselves
    changes:
      - title: Add a retry queue
        difficulty: medium
        impact: medium
    bugs:
      - title: A customer could be charged twice
        severity: high
        difficulty: medium
        impact: high
  ask:
    title: Ask the customer to try again
    consequences:
      - Simple to build, but some customers will leave
```
````

## Features

### Write together

- **Rich editor or Markdown** for the same page, with tables, checklists, images and code blocks. Only the blocks you change are rewritten, so diffs stay small.
- **[Live co-editing](#build-docs-together-live)** in the rich editor, with everyone's cursors.
- **Comments** on any passage, with replies, @mentions and an inbox.
- **Scratchpad** for plans that are not decided yet. When a note is ready, move it into the pages.

### Keep docs true

- **Links to code and services**, with a mark on every page whose code has changed since.
- **Pull request checks** with a ready-made GitHub Actions workflow, and a webhook for other CI systems.
- **Reviews and proposals**, with reviewers per folder set in a file like GitHub's CODEOWNERS.
- **Full history.** Every save is a git commit. Compare versions as the page reads, and restore any of them.

### Work with AI agents

- **A built-in MCP server** for reading, searching, commenting on and changing pages.
- **Summaries on pages**, so an agent can pick what to read without opening everything.
- **Limited access.** A token can be read-only, or allow changes only as proposals that a person approves.

### Show more than text

- **Diagrams:** Mermaid, Graphviz and D2, plus PlantUML, C4, DBML and others through [Kroki](https://kroki.io). Excalidraw and draw.io files are shown as drawings.
- **API references** from OpenAPI, AsyncAPI and Protobuf files.
- **Designs:** live Figma embeds, and pinned designs that record the version agreed for a piece of work.
- **[Decision trees](#decision-trees-see-what-a-choice-costs-before-you-make-it)** that readers click through, with the consequences of each choice.
- **Interactive prototypes:** HTML pages and React components that run in a sandbox.
- **Files:** PDF, Word, spreadsheets and video in the page, and copies of Google Docs that stay up to date.

### Own your content

- **Plain Markdown in git.** Clone it, edit it locally and push. Sync both ways with GitHub or another git host.
- **Self-hosted**, one organization per installation, with Google sign-in and viewer, editor and administrator roles.
- **Fast to get around**, with full-text search and a **⌘K** switcher.

## Who it's for

- **Engineers** write Markdown from their own editor and see the docs their pull request affects.
- **Product owners** keep decisions and specs that say which APIs they depend on.
- **QA** writes test plans that show up when an interface they cover changes.
- **AI agents** get the right pages first, and a safe way to propose updates.

Once it is running, the guide at `/guide` explains every feature and how to set it up.

## Where it is going

Documentation and development usually happen in different places, and drift apart. AI agents make that gap matter more: they change code quickly, and they are only as good as the context they are given.

SeeAlso is an ongoing effort to close that gap, guided by three ideas:

- **Docs are part of development.** A change to the code should show which pages and services it affects, and the pages should be updated along with it.
- **People and agents share the same pages.** Agents read what the team wrote, and propose changes the team can review.
- **Everyone can take part.** Product, design, QA and engineering work in one place, each in the way that suits them.

Expect features to change as the project grows. Back up your data before you upgrade.

## Run it

You need Go 1.26.12 or newer, Node 22.12 or newer, Docker (for Postgres) and git 2.38 or newer.

```sh
git clone https://github.com/nightDevz/seealso.git
cd seealso
make run
```

This starts Postgres, an S3-compatible store ([RustFS](https://github.com/rustfs/rustfs)) and Kroki in Docker, builds the web app and runs the server. Open <http://localhost:7480> and sign in with any email address. The first person to sign in becomes the administrator and creates the first workspace.

`make run` turns on development sign-in, which lets anyone who can reach the server sign in as anyone. The server listens on `127.0.0.1` only by default. Do not expose it like this.

## Work on it

| Command | What it does |
|:--|:--|
| `make run` | Builds the web app and runs the server on port 7480 |
| `make dev-web` | Runs the web app with live reload on port 5173, using the server from `make run` |
| `make test` | Go tests, TypeScript check and the editor's tests |
| `make smoke` | Drives the real app in Chrome on an empty database: two people write the same page at once, hold it alone for the Markdown, save, merge, review a proposal, organize folders by dragging, open every kind of file, upload and play a video, set reviewers, propose, ask for changes, approve and accept, comment on a passage, reply and resolve, change roles and lose access, jump with ⌘K, read a change as the page reads, settle a clash, find what changed lately and what links where. Needs ffmpeg for the test video. Screenshots go to `web/tests/shots/` |

To find your way around the code, read [how SeeAlso is built](docs/architecture.md).

The Go tests need the development database running (`make db`); each test creates and drops its own database. Kroki takes about 130 MB of memory when idle and 200–270 MB while it draws (measured here; the project publishes no figure); the compose file caps it at 512 MB.

## Deploy

`deploy/` has everything for one machine: the `Dockerfile` at the top of the repository builds one image (the server, the web app and git, 137 MB), and `deploy/docker-compose.yml` runs it with Postgres and [Caddy](https://caddyserver.com), which gets an HTTPS certificate by itself.

```sh
cd deploy
cp .env.example .env    # the domain, a database password, a secret key, Google sign-in
docker compose up -d --build                  # add --profile kroki for PlantUML and other diagrams
```

1. Point the domain at the machine and open ports 80 and 443.
2. In the Google Cloud console, make an OAuth client ("Web application") with the redirect URI `https://<domain>/api/auth/google/callback`, and put its ID and secret in `.env`. Set `SEEALSO_GOOGLE_DOMAIN` to your Workspace domain so that only your colleagues can sign in.
3. Put your own address in `SEEALSO_ADMIN_EMAILS`, so that you are the administrator once you sign in, whoever signs in first. Without it, the first person to sign in becomes the administrator. Everyone who signs in can read every workspace and comment (the viewer role); give people more under **Settings › People**, or set a workspace to *cannot see it* there.

The container listens on port 7480 inside, keeps everything in `/data`, runs as an unprivileged user and has a health check (`GET /api/health`, which answers 200 when the database is reachable). It works behind any proxy that passes WebSockets and sets `X-Forwarded-Proto`; `SEEALSO_PUBLIC_URL` must be the address people use.

**Back up** the `postgres` and `seealso` volumes (and the S3 bucket, if you use one). The `seealso` volume holds the git repositories, so `git clone` from the server is also a copy of the pages, but not of comments, roles or drafts, which are in Postgres.

**Upgrading** is `docker compose up -d --build` after pulling the new code; database changes are applied when the server starts.

This setup was tested on a laptop with `localhost` and Caddy's own certificate, not on a public domain with Let's Encrypt.

## Configuration

The server is configured with environment variables.

| Variable | Default | Meaning |
|:--|:--|:--|
| `SEEALSO_ADDR` | `127.0.0.1:7480` | Address to listen on |
| `SEEALSO_PUBLIC_URL` | `http://localhost:7480` | The address people use. It appears in clone URLs, webhook URLs and the Google sign-in redirect |
| `SEEALSO_DATABASE_URL` | the Docker database | Postgres connection string, like `postgres://seealso@db.example.com:5432/seealso?sslmode=require` |
| `SEEALSO_DATABASE_HOST`, `SEEALSO_DATABASE_PORT`, `SEEALSO_DATABASE_NAME`, `SEEALSO_DATABASE_USER`, `SEEALSO_DATABASE_PASSWORD`, `SEEALSO_DATABASE_SSLMODE` | none | The parts of the connection, each replacing the same part of `SEEALSO_DATABASE_URL`. Without the URL they are used alone, with port `5432` and user and database `seealso`. The password needs no escaping, so it can come straight from a secret |
| `SEEALSO_DATA_DIR` | `data` | Where the git repositories and the key file are kept |
| `SEEALSO_GOOGLE_CLIENT_ID`, `SEEALSO_GOOGLE_CLIENT_SECRET` | none | Turns on Google sign-in. In the Google console, set the redirect URI to `<public URL>/api/auth/google/callback` |
| `SEEALSO_GOOGLE_DOMAIN` | none | Only accounts from this Google Workspace domain may sign in |
| `SEEALSO_ADMIN_EMAILS` | none | The installation's administrators, comma-separated. Their accounts are made when the server starts, before they first sign in; with a Google domain set, each must be in it. When set, the first person to sign in is no longer made an administrator, and the people named cannot be removed in the app |
| `SEEALSO_MAKER_CREDIT` | on | `false` leaves the maker's credit off the landing page, for an organisation running its own SeeAlso |
| `SEEALSO_FIGMA_EMBEDS` | on | `false` shows Figma links as plain links instead of live designs, and keeps figma.com out of the page policy |
| `SEEALSO_DEV_LOGIN` | off | `true` turns on development sign-in |
| `SEEALSO_SECRET_KEY` | a key file in the data directory | 32 bytes, base64. Encrypts the access tokens stored for remotes |
| `SEEALSO_WEB_DIR` | `web/dist` | The built web app |
| `SEEALSO_ALLOWED_ORIGINS` | none | Other origins allowed to call the API, comma-separated |
| `SEEALSO_S3_ENDPOINT` | none | An S3-compatible store for videos and large files, like `https://s3.eu-west-1.amazonaws.com`. `http://` turns TLS off. Without it, they are kept in `<data dir>/media` |
| `SEEALSO_S3_BUCKET`, `SEEALSO_S3_REGION` | `seealso`, none | The bucket (made if missing) and its region |
| `SEEALSO_S3_ACCESS_KEY`, `SEEALSO_S3_SECRET_KEY` | none | Credentials for the store |
| `SEEALSO_MAX_UPLOAD_MB` | `2048` | The largest file that can be uploaded or pushed with Git LFS |
| `SEEALSO_ALLOW_PRIVATE_REMOTES` | off | `true` lets a synced repository be on a private, loopback or link-local address (a git server in the same network). Off, only public https addresses are accepted, so a workspace administrator cannot make the server reach internal services |
| `SEEALSO_KROKI_URL` | none | A Kroki server, like `http://127.0.0.1:55493`. Without it, PlantUML, DBML and the others are shown as their source |
| `SEEALSO_GOOGLE_REFRESH` | `5m` | How often linked Google Docs are checked for changes (at least `1m`) |

The server refuses to start if neither Google nor development sign-in is configured.

To back up an installation, back up the Postgres database, the data directory and the large-file bucket. The pages themselves are in the data directory, as ordinary bare git repositories.

## Git, GitHub and agents

All three are set up under **Settings** in a workspace, which shows the exact commands with your addresses filled in.

- **Git.** `git clone <public URL>/git/<workspace>.git`. Git asks for a user name (anything) and a password (an access token). A push appears in the browser at once. Forced pushes and branch deletions are refused.
- **GitHub.** An administrator connects a repository with its https address and an access token (local paths, `file://`, `ssh://` and internal addresses are refused). Changes made here are pushed; changes made there are pulled and merged. If both sides changed the same lines, the sync stops and says so, and nothing is overwritten.
- **Large files and git.** A clone without [Git LFS](https://git-lfs.com) gets the small pointer files instead of videos; with it, `git lfs` downloads and uploads them through the server, with the same token. Pushing a large file without Git LFS keeps it in git as an ordinary file.
- **Google Docs.** Google sign-in must be configured. The first time someone links a Doc, Google asks them to let SeeAlso read their Google Drive files (read only); the same redirect URI as sign-in is used. The copy is refreshed with that person's access. If they lose access or leave, the page says so, and anyone who can edit can take it over with **Use my access**.
- **Agents.** The MCP endpoint is `<public URL>/mcp`, with the token as a bearer token. The server's instructions tell agents to start with `get_overview` and to read a summary marked stale with care. `write_document` and `edit_document` require a `summary` for Markdown files (two to four sentences, at most 1,000 characters); `update_summary` changes only the summary. A token with the scope *read* can only read. With *propose*, changes go into a proposal that a person accepts or discards under **Proposals**. With *write*, changes are saved directly, as the token's owner, except in folders that need review: there the change goes into a new proposal, and the tool's answer says so. A move by an agent rewrites links the same way a move in the browser does. Agents can read and add comments (`list_comments`, `add_comment`); their comments are marked as written by an agent. An agent mentions someone by writing `@` and their email address in a comment; `list_people` lists who can be mentioned.

### Reviewers

The rules are a file in the workspace, `.seealso/reviewers`, written like GitHub's CODEOWNERS and edited under **Settings › Review**. Each line is a pattern and the email addresses of the people who approve changes to matching files:

```
# The last matching line wins.
/policies/          hr-lead@example.com ana@example.com
/policies/drafts/                       # no names: no review here
*.proto             platform-lead@example.com
```

A pattern with a slash at the start or in the middle is relative to the workspace's root, otherwise it matches at any depth; a slash at the end means a folder; `*`, `?` and `**` work as in CODEOWNERS. A line whose names are all unknown leaves the files to administrators. Workspace administrators can approve anything, and only they can change the rules, in the browser or with git. A change that touches several reviewed folders needs an approval for each. An approval counts only for the version of the proposal it was given on, and the browser sends the version the reviewer is looking at: if the author has changed the proposal meanwhile, the approval (or the accept) is refused and the page shows the new version.

A push to `main` that touches a reviewed folder, by someone who cannot approve it, is refused with a message that says how to propose it instead: `git push origin HEAD:propose/<short name>`. Such a branch becomes a proposal at once; pushing to it again adds to the proposal. A push is judged by the rules as they were before it, so a push cannot loosen the rules that judge it.

Not reviewed: changes pulled from GitHub (the host has its own review), refreshes of linked Google Docs, and the link rewrites a move makes in other pages (the move itself is reviewed by where the moved pages were and where they go).

## Known limits

- **Reading cannot be limited by folder.** Roles apply to a whole workspace. Make a separate workspace for pages only some people may read.
- **Access does not end by itself when someone leaves.** Sessions last up to 30 days and access tokens do not expire, so deactivate their account on the **People** page.
- **One approval is enough.** There is no "two approvals" rule, and a reviewer can approve their own change.
- **Comments, roles, drafts and Scratchpad notes are in Postgres, not git.** A clone does not include them, so back up the database too.
- **Scratchpad notes have no history.** A deleted note cannot be brought back.
- **Drawings, spreadsheets and Office files can be viewed, not edited.** Previews are simplified, and PowerPoint has none.
- **Only Google Docs can be linked**, not Sheets or Slides.
- **Editing together works in the rich editor only.** The Markdown source editor is for one person at a time.
- **There are no email notifications**, only the inbox in the app.
- **Some connections are not yet tested against the real service:** GitHub sync with github.com, Google Docs linking, Figma embeds and the `git lfs` client.

## License

SeeAlso is free to use, not for resale. It is available under the MIT License with the [Commons Clause](https://commonsclause.com/): you may use it, including at work, and change and share it, but you may not sell it, or charge for a product or service (hosting and support included) whose value comes entirely or substantially from it. The full terms are in [LICENSE](LICENSE), and they are what counts.

This covers SeeAlso's own code. Third-party software keeps its own license, such as draw.io's viewer in [web/public/vendor/drawio](web/public/vendor/drawio/LICENSE).
