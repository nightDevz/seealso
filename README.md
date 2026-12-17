# SeeAlso

SeeAlso is a documentation app for teams. People write pages in the browser, in a rich editor or as Markdown. Every workspace is a git repository, so the same pages can be edited with any local editor, synced with GitHub, and changed by agents, and every change has a history.

It is self-hosted, one organization per installation.

## What works today

Visitors who are not signed in first see a landing page at `/` (also at `/about`, for anyone): what SeeAlso is, the problems it solves and its features, with a **Sign in** button. Signing in is at `/sign-in`. Links to pages, and a failed Google sign-in, go straight to signing in.

A guide at `/guide`, open with or without signing in, explains every feature, says which ones need a workspace administrator or the server's administrator to set them up, and gives the steps. It is linked from the landing page and from the **?** button in the app's top bar; each topic has its own link (`/guide#pinned-designs`). The guide's text is in `web/src/pages/GuidePage.tsx`: update it when a feature changes.


Phases 1 to 3 of the plan: Markdown pages end to end, files of many kinds around them, review (comments and proposals), roles, and a container to deploy.

- **Writing.** A rich editor and a Markdown source editor for the same page, with tables, checklists, code blocks, images (upload, paste or drop) and links between pages.
- **Diagrams.** Mermaid, Graphviz and D2 are drawn in the browser. PlantUML, C4, DBML, ditaa, nomnoml, Vega and the other languages of [Kroki](https://kroki.io) are drawn by a Kroki server you run next to SeeAlso. All of them work as code blocks or as files of their own (`.mmd`, `.dot`, `.d2`, `.puml`, `.dbml`), while editing and when reading. Excalidraw (`.excalidraw`) and draw.io (`.drawio`) files are shown as drawings; `.drawio.svg` and `.drawio.png` are pictures already.
- **Decision trees.** A ` ```decision-tree ` block (YAML) in a page or Scratchpad note becomes documentation readers click through. Each step is a decision with options, or an outcome, and may list its consequences, the changes it needs and the bugs to expect. A change or bug can be text, a page, code (`repo:path`) or a link such as an issue, with a severity and status, and rated by `difficulty` and `impact` (high, medium, low; a bug's severity stands in for a missing impact). **Walk through** shows one step at a time, the choices so far, and everything the chosen path brings, with a **To fix** count of its changes and bugs by difficulty and by impact. **Flow** draws it as a diagram (React Flow, laid out with dagre, loaded only when opened), with options as labelled arrows, the path taken highlighted, and a full-screen mode with the step beside it. **Map** shows every step as an outline. **Copy path** puts the path taken on the clipboard as Markdown (choices, options not taken, consequences, changes and bugs, and where the tree is) for an agent or a ticket. The editor's diagram menu inserts an example. The Guide has a working sample and guidelines for writing a good tree.
- **Artifacts.** An `.html` file, or a React component (`.jsx`/`.tsx` with a default export) such as the prototypes Claude makes, runs in the page, with **Desktop** and **Phone** widths, run again and full screen, and its source a click away. React components are compiled in the browser (Sucrase) and may use Tailwind classes, npm packages from esm.sh and the `@/components/ui/…` components Claude's artifacts import (a small stand-in, `web/public/vendor/artifact-ui.js`). Nothing runs until the reader chooses **Run** (remembered for that version, in that tab), under a note of who last changed it. They run in the sandboxed frame: no access to SeeAlso, its sign-in or other pages; scripts, styles, pictures and requests only to this server and a few public CDNs (cdnjs, jsDelivr, unpkg, esm.sh, Tailwind); no pop-up windows; and the app's own policy stops the frame navigating elsewhere. WebRTC is removed as well, best effort (a frame the artifact makes gets its own). Artifact files are listed with the pages in the sidebar. An artifact can also sit inside a page or a Scratchpad note, as a fenced code block with the language `artifact-html`, `artifact-react` (or `artifact-jsx`) or `artifact-tsx`: it runs in place, behind the same **Run** (asked again when its code changes), with its code under **Code**.
- **Files.** PDFs are shown page by page, Word documents (`.docx`) as a page, spreadsheets (`.xlsx`, `.xls`, `.ods`, `.csv`) as tables with a tab per sheet. All of this happens in the browser. The text of Word, Excel and PowerPoint files is searchable.
- **Downloads.** A page downloads as its Markdown and any file as itself; a folder, or every page, as a zip with everything in it (large files read back from the media store). A Scratchpad note downloads as Markdown, a Scratchpad folder or the whole Scratchpad as a zip of notes. A React artifact also downloads as an HTML page that runs on its own, loading React and its packages from the CDNs. Anyone who can read the workspace can download.
- **Video and large files.** Videos, and any file over 5 MB, go to an S3-compatible store (or a folder on disk); git holds a small Git LFS pointer. Videos play in the page and can be seeked. Clones with `git lfs` installed get the files themselves.
- **Figma.** A Figma link on a line of its own (a design, prototype, FigJam board or Slides deck) is shown in the page as the live design, in Figma's own embed viewer, with an **Open in Figma** link; the editor's **Figma design** button adds one. A Figma link inside a sentence stays a link. The page's Markdown keeps the plain link. An administrator of the installation can turn embeds off with `SEEALSO_FIGMA_EMBEDS=false`.
- **Pinned designs.** A Figma file keeps changing after work starts, often under several links, and soon shows things nobody planned to build yet. **Pin a Figma design** on a page records the version agreed for a piece of work: a title, the version's name from Figma's version history, a link to that version, the frames in this work with a picture of each (exported from Figma and uploaded), what the design shows that is *not* part of this work, and notes. The pin is a ```` ```figma-pin ```` block in the page's Markdown, and the pictures are kept next to the page under `designs/`, so the agreed design stays readable and versioned with the page whatever happens in Figma later. Moving a pin to a later version is its own change in the page's history. The page shows the pin as a card, with **Compare with the latest design** to open the live design beside it. Pinning a design of a Figma file that another page already pins, under any link, says so. Agents read the block, look at the pictures with the `read_image` tool, and are told to leave out what is out of scope. Figma's API is not used: version links open only for people who can edit the file, and the API's limits are tight without paid seats, so the stored pictures are the spec.
- **API docs.** OpenAPI (and Swagger 2) and AsyncAPI files are shown as an API reference, Protobuf files as tables of services, messages and enums, each with its source below.
- **Google Docs.** Link a Google Doc into a folder, and a Markdown copy of it is kept there and refreshed every few minutes, with its images. The Doc is still edited in Google Docs.
- **Structure.** Folders are yours to design, and are organized in the list of pages the way files are in a file manager: select a folder and make a page or a folder in it, drag pages and folders from one folder to another, rename in place, drop files in from the computer. Moving or renaming rewrites the links that would otherwise break. The navigation, the table of contents, breadcrumbs and previous/next links are built from the files. A page's front matter (`title`, `order`) sets its name and position.
- **Who wrote it.** Under its title, every page shows who created it and who changed it last, with their pictures and when (from the file's git history, following renames). A Scratchpad note does the same.
- **Always current.** A page someone has open follows changes saved elsewhere, by another person, a git push or an agent over MCP, without a reload, with a notice saying who changed it and how.
- **Light and dark.** The appearance button in the top bar chooses light, dark or the computer's setting (the default). The choice is kept in the browser. Diagrams drawn with Mermaid follow it.
- **Around a page.** The front page and every folder page list what changed most recently in them, newest first, with who changed it. Every page lists the pages that link to it.
- **Versions.** Every save is a git commit. Each page has a history, and any version can be read or restored. A change is shown as the page reads, with the words added and removed marked in place; a switch shows the Markdown lines instead. Proposals show their changes the same way.
- **Working together.** Several people can edit a page at the same time in the rich editor: everyone sees the others' cursors and what they type as they type it, and the first to save saves what all of them wrote. The Markdown source editor is used by one person at a time; the others are asked to wait and can carry on when that person switches back. One shared draft per page, stored as you type. A change saved elsewhere while you edit is merged into the draft. Where both changed the same lines, the two texts are shown side by side and you choose which to keep, for each clash, or keep both; the source editor is one click away for anything else.
- **Scratchpad.** Plans and drafts that are not official yet live in the Scratchpad, under the pages in the sidebar. Anyone who can open the workspace, viewers included, can start a note and write in it, several people at once, with no Save: what is typed is kept. A note opens for reading, drawn like a page, and follows what others write as they go; **Edit** (or **Edit with them**, when someone is writing in it) opens the shared editor, and **Done** goes back to reading. A note just made opens for writing. Notes can be sorted into folders, nested if wanted: make one with the folder button beside **+**, drag a note onto a folder (or onto the empty part of the list for the top), or use **Move to folder…** on a note; a folder's menu makes a note or a folder in it, renames it, or deletes it once it holds no notes. Folders are open to the same people as the notes, and stay open or closed per browser. When a note is ready, an editor uses **Move to pages…** to choose a folder and a file name, and it becomes a page with a history, or a proposal where that folder is reviewed. The note stays in the Scratchpad, read only, with a link to what it became. Its author or an administrator can delete a note. Agents read the Scratchpad with `list_scratch_notes` and `read_scratch_note`, and with a token of scope *write* start, change and file notes (`create_scratch_note`, `edit_scratch_note`, `move_scratch_note_to_folder`); an agent cannot change a note while someone is writing in it in the app, since the shared editor would undo the change.
- **Comments.** Select text in a page and comment on it. The passage is highlighted, with a comment icon in the margin beside it (and the number of threads, when several start on that line); clicking either opens the thread. The thread follows its passage as the page changes; if the passage is gone, the thread says so. Threads can be replied to, resolved and reopened, and comment on a whole page or a proposal works too. Typing `@` in a comment offers the people who can open the workspace; mentioning someone puts the thread in their inbox (the bell), marked as a mention, even if they never wrote in it. Anyone who can read a workspace can comment.
- **Review.** Folders can have reviewers, set in **Settings**. A change there is proposed instead of saved, and the page stays as it is until a reviewer approves and accepts the proposal. Reviewers can ask for changes, and the author changes the proposal; an approval counts only for the version it was given on. Anyone can also choose to propose a change anywhere. The rule holds for every way in: the browser, git pushes and agents.
- **Inbox.** The bell in the top bar lists proposals waiting for your approval and replies in threads you took part in, kept current as they happen. There is no email.
- **Search.** Full-text search over titles and text, with the matching passage shown under each result; table cells and alerts are searched as text. **⌘K** (Ctrl+K on Windows and Linux) opens a switcher that jumps to a page by part of its name or path, lists recent pages, and adds pages whose text matches; **/** focuses the search box.
- **Git.** Clone the workspace, edit locally, push. Two-way sync with GitHub or any git host, with a webhook for immediate pulls.
- **Summaries for agents.** Each page can carry a short `summary:` in its front matter. It is shown above the page, or the page says it has none, and anyone who can edit adds, changes or confirms it there (**Add a summary**, **Review summary**); in a reviewed folder that becomes a proposal. In the list of pages and on folder pages, a dot after each page says whether it has a summary (blue), has one that may be out of date (amber) or has none (an empty ring); folder pages also show each page's summary. Agents start from `get_overview`, which lists every document with its summary and length, then read only what they need, a whole page or one section (`read_section`). An agent that creates or changes a page must give a summary of it as it will be after the change; the server writes it into the front matter. When someone changes a page's text without touching its summary, the summary is marked as possibly out of date, on the page and for agents, until it is rewritten or an agent confirms it. The same overview is served as `/api/workspaces/<workspace>/llms.txt` and `/overview` for agents that use HTTP instead of MCP.
- **Pages linked to code and services (optional).** Most pages, like product decisions, QA plans and how the team works, describe no code and show none of this; a small button in the page's header links one if wanted. A page can list, in its front matter:
  - `covers:` the code it describes, as `repository:path` entries: a file, a folder ending in `/`, or a pattern with `*` and `**`. An entry without `repository:` matches that path in any repository.
  - `provides:` the APIs, events or queues its service offers, by name (for example `event:invoice.created`), each optionally followed by the `repository:path` of the code that implements it.
  - `consumes:` the ones it depends on, by name. A QA plan or a decision can depend on an API too.

  The page shows them under its summary (**Code and services**), with links to the pages on the other side: who uses what it provides, who provides what it uses. An administrator adds the code repositories in **Settings › Code repositories**, and each gets a webhook address and a secret.
  - **On push.** GitHub and GitLab push webhooks work as they are; anything else (AWS CodeCommit, Bitbucket, a CI job) posts the changed files with `curl`. A push that changes covered code marks the pages that cover it: the page lists the commits it has not caught up with, the list of pages shows a mark, and agents are told. A page updated after a commit was made is not marked for it, so docs changed along with the code are not flagged. Changing the page's text, or **Still accurate**, clears the mark.
  - **On pull requests.** A GitHub Actions workflow, given under each repository in Settings, posts the files a pull request changes to `<webhook address>/check` and comments on the pull request: the pages that describe the changed code, and for each interface the change implements, the pages that use it (other services, QA plans, decisions). It updates its one comment on later pushes, and never blocks a merge. Other CI systems post `{"paths": [...]}` there with the secret and get the comment as Markdown.
  - **For agents.** Before changing code, an agent calls `docs_for_paths` with the files, and gets the pages that describe them with their summaries, and the interfaces they implement with the pages that consume each. `mark_doc_current` clears a mark after it checked the page.
- **Agents.** An MCP server with 31 tools for reading, searching, commenting on and changing pages, including `validate_document`, which checks a page's links, headings, diagrams and decision trees before an agent saves it, and `block_formats`, which gives the exact format of decision trees, artifacts and pinned designs. Writes answer with warnings about mistakes in decision trees, such as options leading nowhere or changes and bugs without ratings. Two MCP prompts, `decision_tree` and `investigate_decision_path` (slash commands in Claude Code), start an agent on writing a tree or checking a copied path, with the guide to writing a good tree attached; `block_formats` returns the same guide. A token can be limited so that an agent's changes wait as a proposal until a person accepts them.
- **Roles.** Each workspace has viewers (read and comment), editors (also change pages) and administrators (also manage the workspace), set under **Settings › People**, plus a role for everyone else who signs in, which can be *cannot see it*. Everyone who signs in is a viewer of every workspace (reads and comments) unless given another role; this can be changed per workspace. Someone removed from a workspace loses access to it even if everyone else may read or edit it, until they are added again. People can be added by email before they first sign in. A change applies at once, also to pages and live documents people have open. Administrators of the whole installation are chosen on the **People** page (account menu), or named before installing with `SEEALSO_ADMIN_EMAILS`. On that page they can also **deactivate** an account: it is signed out everywhere, its access tokens are deleted, and it cannot sign in again until reactivated. Access tokens can read, propose or write, but never make other tokens: that, and creating workspaces, takes signing in in the browser.
- **Sign-in.** Google (optionally limited to one Workspace domain), or a development sign-in.

Not built yet: editing drawings, spreadsheets or Office files here. See [Known limits](#known-limits).

## Run it

You need Go 1.26, Node 22.12 or newer, Docker (for Postgres) and git 2.38 or newer.

```sh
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

## How it is built

```
cmd/seealso         the server's entry point and configuration
internal/gitstore   git, driven through the git binary: commits without a checkout, merges, HTTP
internal/store      Postgres: people, tokens, drafts, the search index, remotes, proposals, reviews, comments
internal/review     the reviewer rules and the git pre-receive hook that enforces them
internal/markdown   titles, headings and links of a Markdown file
internal/core       the rules: every change, from any source, goes through here
internal/media      the large-file store: S3 or disk, Git LFS pointers
internal/server     the HTTP API, the live channel and the relay for editing together (WebSocket), git over HTTP, Google sign-in, roles, the security policy
internal/mcpserver  the MCP tools
web/                the web app: React, Tiptap for the rich editor, CodeMirror for source
web/src/viewers     previews of files: pdf.js, mammoth, SheetJS, Excalidraw, Scalar, AsyncAPI, draw.io
spikes/             the two experiments from before Phase 1 that the design rests on
```

Four decisions shape most of the code.

**Git holds the content, Postgres holds everything else.** Pages, images and their history live in one bare git repository per workspace. Postgres holds what git cannot: who people are, drafts, the search index, sync state. The search index can be rebuilt from git, and is at startup if it has fallen behind.

**One path for changes.** A save in the browser, a git push, an agent's edit and a sync from GitHub all end in the same function (`core.HeadChanged`), which updates the index, tells open browsers, and pushes to remotes. A change that arrives while someone is editing is merged into that person's draft with a three-way merge, the same way for every source.

**A folder is a path, with one exception.** Git stores files, not folders, so a folder exists because something is in it. A folder that is made empty, or emptied by moving or deleting, is kept with an empty `.gitkeep` file, which the web app does not show. A move (`core.Move`) is one commit that also rewrites the relative links inside the moved pages and the links to them from other pages (`markdown.RewriteLinks`, which changes link destinations and nothing else), and takes an unsaved draft along with its page.

**Other people's viewers run in a sandbox.** The API references (Scalar, AsyncAPI) and the draw.io viewer are large third-party programs fed with whatever is in a file. They run in iframes (the server's `/sandbox` page, given its document by `postMessage`) with no access to this site (no cookies, no API) and a policy that lets them load nothing but their own script from this server; the OpenAPI reference may call only the servers its description lists, for "try it". Scalar's telemetry is off. Excalidraw's fonts and the draw.io viewer are served from this server, not a CDN: Excalidraw lists a CDN as a fallback for its fonts, and the browser did use it, so the build replaces that fallback with this server (`web/vite.config.ts`), and stops if a new Excalidraw version moves it. Diagrams drawn by Kroki, D2 and Graphviz are shown as images, so nothing in them can run.

**The app has a Content-Security-Policy**, a second line of defence behind DOMPurify (`internal/server/csp.go`). Scripts only from this server, no `eval`; inline styles are allowed (Mermaid puts `<style>` in its diagrams); pictures may come from any `https` address, because Markdown pages show pictures from elsewhere; requests go only to this server. The viewers could not run under it inside a `srcdoc` frame, which inherits the page's policy; that is why they run in `/sandbox`, which has a policy of its own.

**The rich editor does not rewrite what you did not touch.** A rich editor cannot represent every Markdown construct, and its own output reformats what it can. So a save copies the original text of every block that was not changed and generates Markdown only for the blocks that were (`web/src/editor/engine.ts`). A page nobody edited is saved byte for byte, and changing one sentence changes one paragraph in the file and in the diff. Raw HTML and front matter are never parsed by the editor; they are kept as written. Before saving, the new text is parsed again and compared with what the editor shows, and if they differ the person is told which part.

**Editing together is a shared document, relayed.** Everyone in a page's rich editor holds the same [Yjs](https://yjs.dev) document (a CRDT): each edit is an update that can be applied in any order and all copies come out the same. The server does not read the updates (`internal/server/collab.go`): it keeps those of each page being edited, hands them to whoever joins, and passes each new one to everyone else; the room ends when its last person leaves, and the next person starts it again from the stored draft. The browsers still turn the document into Markdown and store it as the draft as they type, with the same care for untouched blocks: the text the document was loaded from travels inside it, so everyone writes back from the same one. One of them, the leader, folds changes saved elsewhere into the shared document; a clash makes that person hold the page alone until it is settled. The Markdown source editor holds the page alone too, because two representations of one page cannot be edited at once.

**A change is shown as readers see it.** Both versions of a page are rendered, and the blocks at the top level (paragraphs, headings, lists, tables) are compared as whole units (`web/src/markdown/rendereddiff.ts`). A block that is the same in both is shown once. Where a block was replaced by one of the same kind that shares at least three words in ten, the words inside are compared, and the new block is shown with insertions underlined and the removed words put back where they were, struck through; a block rewritten entirely is shown twice, as removed and added. Code blocks and diagrams are compared as text, not drawn. The Markdown line view is always a switch away, and is the only view for files that are not Markdown.

**Summaries are front matter, staleness is in the index.** A summary is the `summary:` key of a page's front matter, so it is versioned, reviewed in proposals and present in a clone; the server writes it for agents without touching the rest of the file (`internal/markdown/summary.go`). The search index keeps each page's summary and a hash of its text, plus the hash the text had when the summary was last written or confirmed. They differ when the text changed under an unchanged summary, which is what "stale" means. An agent's direct save with a summary confirms it.

**Scratchpad notes are rows, not files.** A note is a row in Postgres (`internal/core/scratch.go`), written in the same shared editor as a page, with its own room in the relay. Whoever types stores the note's Markdown a moment later, and its title follows its first heading. Moving a note saves it as a page through the same path as any other save, so reviewers apply; its links, written as if from the top of the workspace, are rewritten for the folder it goes into.

## Known limits

- **Google sign-in has not been run against Google.** It is written and compiles, but there were no credentials to test it with. Expect to fix something the first time.
- **GitHub sync has been tested against a local git repository, not against github.com.** The webhook signature check is tested.
- **New workspaces let everyone edit.** The role for people who are not members starts as *editor*, as before roles had a screen. Change it under **Settings › People** for a workspace that should be private or read-only.
- **Roles are per workspace, not per folder.** Who may approve changes in a folder is set with reviewers; who may *read* a folder cannot be limited. Make a separate workspace for what only some people may read.
- **Removing someone from a workspace does not end their session or their tokens.** They lose access to that workspace at once, but stay signed in to the rest. To shut someone out entirely, deactivate their account on the **People** page. Nothing notices when someone leaves the Google Workspace: their session lasts up to 30 days and their tokens do not expire, so deactivate them when they leave. Tokens have no expiry date.
- **The policy is not applied in development** (`make dev-web` serves the app from Vite), so a policy problem shows only in a build (`make run`, `make smoke`).
- **Excalidraw draws text with whole fonts**, not subsets: its subsetting evaluates a string as script, which the policy forbids. Drawings look the same; the image is larger.
- **Google Docs linking has not been run against Google.** The Drive calls are tested against a fake. Only Google Docs can be linked, not Sheets or Slides; Google's own Markdown export decides how the copy looks (comments and suggestions are left out).
- **Git LFS has been tested over HTTP, not with the `git lfs` client**, which was not installed where this was built.
- **Previews are simplified.** Word previews leave out fonts, page layout, comments and tracked changes; spreadsheets show values, not formulas or formatting, and the first 1,000 rows and 60 columns. PowerPoint files and old `.doc` files are not previewed; their text is searchable. Office files are never converted on the server.
- **Drawings and API descriptions are shown, not edited here.** Edit `.excalidraw` and `.drawio` files in their own apps and upload or push them; OpenAPI, AsyncAPI and Protobuf files can be edited as text.
- **Large files are not deleted from the store** when their page is deleted, because older versions still point to them.
- **In the rich editor**, GitHub alerts (`> [!NOTE]`) look like plain quotes, footnotes and math appear as text, and raw HTML appears as its source. All of them are saved unchanged and shown properly when reading.
- **A list or a table is one block.** Changing one item rewrites the Markdown of that whole list (for example, `*` bullets become `-`). In a rendered change, the words that changed are marked inside the list, so this shows only in the Markdown view.
- **A clash is settled line by line, as git found it.** The resolver offers your text, the other text, or both in that order; another arrangement is made in the source editor (**Edit by hand**). Only the rich editor's page text is merged, never a draft's front matter separately.
- **Moving one thing at a time.** There is no selecting several pages to drag together, and dragging does not set the order inside a folder: that is the `order` in a page's front matter, then the title.
- **Dragging needs a mouse.** On a touch screen, use **Move to…** in a row's menu, which does the same.
- **A page someone is editing cannot be moved or renamed** until they save or close it. That includes yourself.
- **Renaming a page renames its file.** The name in the list is the page's title, from its first heading or its front matter, and changes when that is edited.
- **Links in raw HTML are only partly followed on a move.** `<a href>` and `<img src>` inside the moved page are rewritten. In other pages, only Markdown links to the moved page are; the link check under Settings finds the rest.
- **Comments are kept in Postgres, not git.** They are not in a clone, and a backup of the repositories alone leaves them out. A page moved or renamed in the browser or by an agent takes its threads along; one renamed with a git push does not, and its threads stay with the old path. Threads on a deleted page are hidden, not deleted.
- **A passage is found again by its text.** If the commented text is edited away, the thread is marked as about text that changed. Comments on code blocks drawn as diagrams have no text to anchor to; comment on the page instead. A passage quoted by an agent from the Markdown source may differ from the text shown (for example, `**bold**`), and is then shown as changed.
- **One reviewer is enough per path.** There is no "two approvals" rule, and an author who is a reviewer of a path approves their own change to it.
- **Scratchpad notes have no history.** Only the latest text is kept, a deleted note cannot be brought back, and notes are not in a clone or in search. Once moved, the page has the history.
- **Viewers can write in the Scratchpad.** It is open to everyone who can open the workspace; a token with the scope *read* or *propose* cannot write there. An image added to a note is uploaded into the workspace's `images/` folder, which needs the editor role.
- **Only Markdown pages have summaries.** Diagrams, API descriptions, PDFs and Office files are listed in the overview without one. A copy of a Google Doc cannot keep one, because it is replaced on every refresh.
- **Summaries are not written for you.** People write them in the front matter and agents are required to give them; nothing generates a summary. A page saved in the browser keeps its summary unchanged and is then marked stale. An agent's change that goes through a proposal and repeats the old summary is also marked stale once accepted, since only a direct save confirms it.
- **Figma designs are shown by Figma.** Readers need access to the file in Figma, and Figma asks them to sign in when it is not public, as in Jira and Confluence. Reading such a page loads Figma's viewer from figma.com, which then knows the file was opened. The design is not copied into the workspace, so its history and agents see only the link. Embeds have not been tried against real Figma files; the tests check the address and the page policy only.
- **Pinned designs are copies made by hand.** Someone exports the frames from Figma and uploads them; nothing checks that the pictures match the version named, or notices when the designer publishes a new version.
- **No email.** The inbox in the app is the only notice.
- **Editing together is for the rich editor.** The Markdown source editor and settling clashes hold the page alone. Front matter is each person's own while editing together: the one who saves writes theirs. The shared document lives in the browsers and the server's memory; if the server restarts, the browsers give it back when they reconnect, but a page nobody has open starts again from the stored draft, which can be up to a second or two behind what was typed last.
- **Viewers cannot follow along live.** They can open the draft and see it as it was last stored.

## License

SeeAlso is free to use, not for resale. It is available under the MIT License with the [Commons Clause](https://commonsclause.com/): you may use it, including at work, and change and share it, but you may not sell it, or charge for a product or service (hosting and support included) whose value comes entirely or substantially from it. The full terms are in [LICENSE](LICENSE), and they are what counts.

This covers SeeAlso's own code. Third-party software keeps its own license, such as draw.io's viewer in [web/public/vendor/drawio](web/public/vendor/drawio/LICENSE).
