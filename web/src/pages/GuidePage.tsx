// The guide: how to use SeeAlso, feature by feature, and how to turn on the
// ones that need setting up. Open to everyone at /guide, signed in or not,
// so the landing page and an installation's own people can link to it.
import { useEffect, useMemo, useState, type ReactNode } from 'react'
import {
  AppWindow,
  ArrowRight,
  BookOpen,
  Bot,
  Boxes,
  CheckCircle2,
  Code2,
  FileText,
  FolderTree,
  GitBranch,
  Signpost,
  GitPullRequest,
  History,
  Inbox,
  KeyRound,
  LayoutTemplate,
  MessageSquare,
  NotebookPen,
  Pencil,
  Pin,
  Search,
  Server,
  Settings2,
  ShieldCheck,
  Sparkles,
  Users,
  Workflow,
  Wrench,
} from 'lucide-react'
import { Link } from '../router'
import { DecisionTreeView } from '../components/decisiontree'
import { toSafeHtml } from '../markdown/render'
import { ThemeMenu } from '../components/ThemeMenu'

/** Who has to do something before a feature can be used. */
type Setup = 'on' | 'workspace-admin' | 'server-admin'

const setupWords: Record<Setup, string> = {
  on: 'Ready to use',
  'workspace-admin': 'A workspace administrator sets it up',
  'server-admin': 'Whoever runs the server sets it up',
}

interface Topic {
  id: string
  title: string
  icon: ReactNode
  setup: Setup
  /** One line: what it is for. */
  lead: string
  /** Extra words to find it by. */
  keywords?: string
  body: ReactNode
}

interface Group {
  title: string
  topics: Topic[]
}

const K = ({ children }: { children: ReactNode }) => <kbd>{children}</kbd>
const B = ({ children }: { children: ReactNode }) => <strong className="guide-ui">{children}</strong>

const Turn = ({ children }: { children: ReactNode }) => (
  <div className="guide-setup">
    <h4>
      <Wrench size={14} /> Turning it on
    </h4>
    {children}
  </div>
)

const Sub = ({ children }: { children: ReactNode }) => <h4 className="guide-sub">{children}</h4>

// A decision tree that works on this page, made up for the example.
const sampleTree = `title: How should we retry a failed card payment?
start: when
steps:
  when:
    title: When a card payment fails, what do we do first?
    text: About 4% of card payments fail on the first try. Most failures are temporary; some are final.
    options:
      - label: Retry automatically
        to: auto
        note: The guest does nothing
      - label: Ask the guest to try again
        to: ask
        note: The guest sees an error
  auto:
    title: How many automatic retries?
    consequences:
      - Fewer failed bookings for temporary errors
    changes:
      - code: payments:src/charge/retry.ts
        difficulty: medium
        impact: medium
      - title: Tell final declines apart from temporary errors
        difficulty: high
        impact: medium
    options:
      - label: Once, right away
        to: once
      - label: Up to 3 times with back-off
        to: backoff
  once:
    title: Retry once, immediately
    consequences:
      - Catches short bank timeouts only
    bugs:
      - title: Double charge if the first attempt went through
        link: PAY-101
        severity: high
        status: open
        difficulty: medium
    options:
      - label: Add an idempotency key
        to: idempotency
  backoff:
    title: Up to 3 retries over 2 minutes
    consequences:
      - The booking screen must show "still trying"
    changes:
      - code: web:src/booking/PaymentStatus.tsx
        difficulty: medium
        impact: low
      - title: A queue job for retries that outlive the request
        difficulty: high
        impact: high
    bugs:
      - title: The room hold expires during the retries
        link: PAY-120
        severity: medium
        status: in progress
        difficulty: low
    options:
      - label: Add an idempotency key
        to: idempotency
  idempotency:
    title: Send an idempotency key with every charge
    consequences:
      - The bank returns the first result instead of charging again
    changes:
      - code: payments:src/charge/client.ts
        difficulty: medium
        impact: high
  ask:
    title: Show an error and let the guest try again
    consequences:
      - No hidden second charge
      - Some guests give up, and bookings are lost
    changes:
      - code: web:src/booking/PaymentError.tsx
        difficulty: low
        impact: low
`

/** The sample tree, working as it does in a page: only web links are links here. */
function SampleTree() {
  return (
    <div className="guide-sample">
      <DecisionTreeView
        source={sampleTree}
        markdown={toSafeHtml}
        link={href => (/^https?:\/\//.test(href) ? { href, internal: false } : null)}
        place={() => ({ url: location.origin + location.pathname + '#decision-trees' })}
      />
    </div>
  )
}

const Tip = ({ children }: { children: ReactNode }) => (
  <p className="guide-tip">
    <Sparkles size={14} /> {children}
  </p>
)

const groups: Group[] = [
  {
    title: 'Getting started',
    topics: [
      {
        id: 'start',
        title: 'Signing in and finding your way',
        icon: <BookOpen size={18} />,
        setup: 'on',
        lead: 'Workspaces, the list of pages, search and the top bar.',
        keywords: 'workspace sidebar top bar quick switcher cmd k theme dark light',
        body: (
          <>
            <ol>
              <li>
                Choose <B>Sign in</B> and use your Google account (or the development sign-in on a test server).
              </li>
              <li>
                Pick a <b>workspace</b>. A workspace is one set of pages with its own people and settings, for a team, a product or a department. An administrator of the
                installation creates them, from the list of workspaces.
              </li>
              <li>
                The list of pages is on the left. Folders open with a click; the dot after a page tells you about its summary (see{' '}
                <a href="#summaries">Summaries</a>).
              </li>
              <li>
                The top bar has search, the people reading the same page, the <B>Inbox</B> bell, the appearance button (light, dark or the computer's setting),{' '}
                <B>Settings</B>, and this guide.
              </li>
            </ol>
            <p>
              Press <K>⌘</K> <K>K</K> (<K>Ctrl</K> <K>K</K> on Windows and Linux) to jump to any page by part of its name, and <K>/</K> to search the text of every page.
            </p>
          </>
        ),
      },
      {
        id: 'roles',
        title: 'Roles: who can do what',
        icon: <Users size={18} />,
        setup: 'workspace-admin',
        lead: 'Viewers read and comment, editors change pages, administrators run the workspace.',
        keywords: 'people permissions viewer editor administrator admin access invite',
        body: (
          <>
            <table className="guide-table">
              <thead>
                <tr>
                  <th>Role</th>
                  <th>Can</th>
                </tr>
              </thead>
              <tbody>
                <tr>
                  <td>Viewer</td>
                  <td>Read pages, comment, write in the Scratchpad.</td>
                </tr>
                <tr>
                  <td>Editor</td>
                  <td>Also create, change, move and delete pages, pin designs and link pages to code.</td>
                </tr>
                <tr>
                  <td>Administrator</td>
                  <td>Also manage people, reviewers, code repositories, GitHub sync and the workspace itself.</td>
                </tr>
              </tbody>
            </table>
            <Turn>
              <p>
                In the workspace, open <B>Settings › People</B>. Add someone by email (they can be added before they first sign in) and choose a role. The same section
                sets the role of <b>everyone else who signs in</b>, which can be <i>cannot see it</i> for a private workspace. A change applies at once.
              </p>
              <p>
                Administrators of the whole installation are chosen on the <B>People</B> page in the account menu, or named before installing (see{' '}
                <a href="#install">Running SeeAlso</a>).
              </p>
            </Turn>
          </>
        ),
      },
    ],
  },
  {
    title: 'Writing',
    topics: [
      {
        id: 'organize',
        title: 'Pages and folders',
        icon: <FolderTree size={18} />,
        setup: 'on',
        lead: 'Arrange pages like files on your computer.',
        keywords: 'new page folder move rename delete drag drop upload organize structure order title front matter',
        body: (
          <>
            <ul>
              <li>
                Select a folder, then use <B>New page</B> or <B>New folder</B> at the top of the list.
              </li>
              <li>Drag pages and folders onto another folder to move them. Drop files from your computer onto a folder to upload them.</li>
              <li>
                The <B>⋯</B> button beside a page or folder (or a right-click) has <B>Rename</B>, <B>Move to…</B>, <B>Upload files…</B> and <B>Delete</B>.
              </li>
              <li>Moving or renaming fixes the links that point to the page, so nothing breaks.</li>
              <li>
                Images and other files are hidden from the list; tick <B>Show images and other files</B> at the bottom to see them.
              </li>
            </ul>
            <Tip>
              To put pages in a set order, give each one <code>order: 1</code>, <code>order: 2</code>… in its front matter (the block between <code>---</code> lines at the top
              of the Markdown).
            </Tip>
          </>
        ),
      },
      {
        id: 'editing',
        title: 'Editing a page, alone or together',
        icon: <Pencil size={18} />,
        setup: 'on',
        lead: 'A rich editor and Markdown for the same page, with drafts kept as you type.',
        keywords: 'edit save draft rich markdown source co-editing collaborate together conflict discard',
        body: (
          <>
            <ol>
              <li>
                Open a page and choose <B>Edit</B>.
              </li>
              <li>
                Write in the <B>Rich</B> editor, with the toolbar for headings, lists, checklists, tables, code, links, images, diagrams and Figma designs. Switch to{' '}
                <B>Markdown</B> to edit the source.
              </li>
              <li>
                What you type is kept in a draft straight away, so closing the tab loses nothing. Choose <B>Save…</B>, add a short note about the change, and save it as a
                new version. <B>Discard draft</B> throws the draft away.
              </li>
            </ol>
            <p>
              <b>Together:</b> several people can edit a page at once in the rich editor and see each other's cursors. Whoever saves first saves everyone's text. The
              Markdown editor is used by one person at a time; the others are asked to wait.
            </p>
            <p>
              <b>Clashes:</b> if a page was changed elsewhere while you edited and both changed the same lines, the two texts are shown side by side. Choose{' '}
              <B>Keep mine</B>, <B>Keep theirs</B> or <B>Keep both</B> for each one.
            </p>
            <Tip>Paste or drop an image straight into the editor to upload it next to the page.</Tip>
          </>
        ),
      },
      {
        id: 'diagrams',
        title: 'Diagrams',
        icon: <Workflow size={18} />,
        setup: 'on',
        lead: 'Mermaid, Graphviz and D2 out of the box; PlantUML, DBML, C4 and more with Kroki.',
        keywords: 'mermaid graphviz d2 plantuml dbml c4 kroki excalidraw drawio draw.io sequence flowchart',
        body: (
          <>
            <ul>
              <li>
                In the editor, <B>Insert a diagram</B> adds a starting example: a Mermaid flowchart or sequence, a Graphviz graph, a D2 diagram, DBML tables or a PlantUML
                sequence. Change the text and the drawing follows.
              </li>
              <li>
                In Markdown, a diagram is a code block named after its language, for example <code>```mermaid</code>.
              </li>
              <li>
                A diagram can also be a file of its own (<code>.mmd</code>, <code>.dot</code>, <code>.d2</code>, <code>.puml</code>, <code>.dbml</code>), shown in a page with an image
                link: <code>![](flow.d2)</code>.
              </li>
              <li>
                Excalidraw (<code>.excalidraw</code>) and draw.io (<code>.drawio</code>) files are shown as drawings. Edit them in their own apps and upload them again.
              </li>
            </ul>
            <Turn>
              <p>
                Mermaid, Graphviz and D2 always work. PlantUML, DBML, C4, ditaa, nomnoml, Vega and the other <a href="https://kroki.io">Kroki</a> languages need a Kroki server:
                whoever runs SeeAlso starts one beside it and sets <code>SEEALSO_KROKI_URL</code>. Without it, those diagrams show as their source.
              </p>
            </Turn>
          </>
        ),
      },
      {
        id: 'decision-trees',
        title: 'Decision trees',
        icon: <Signpost size={18} />,
        setup: 'on',
        lead: 'Documentation readers click through: each choice shows its consequences, the changes it needs and the bugs to expect, then the next decisions.',
        keywords: 'decision tree interactive choice option consequence outcome changes bugs risks path walk map flow diagram react flow difficulty impact effort rating copy path clipboard agent prompt slash command sample example guide good effective adr',
        body: (
          <>
            <ul>
              <li>
                In the editor, <B>Insert a diagram › Decision tree</B> adds an example. In Markdown it is a code block named <code>```decision-tree</code>, written in YAML, in a
                page or a Scratchpad note.
              </li>
              <li>
                Each entry under <code>steps:</code> has a <code>title</code>, optional <code>text</code> (Markdown), <code>consequences</code>, <code>changes</code>,{' '}
                <code>bugs</code> and <code>options</code>. Each option has a <code>label</code> and the step it leads <code>to</code>. A step with options is a decision; one
                without is an outcome. <code>start:</code> names the first step.
              </li>
              <li>
                A change or bug can be plain text, a page (<code>../ops/redis.md</code>), code (<code>repo:path</code>, as in <code>covers:</code>) or a web link such as an issue.
                Written out, it takes <code>title</code>, <code>link</code>, <code>severity</code>, <code>status</code>, <code>note</code>, and two ratings:{' '}
                <code>difficulty</code> (how hard it is) and <code>impact</code> (how much code it touches), each <code>high</code>, <code>medium</code> or <code>low</code>. A bug
                without an impact uses its severity.
              </li>
              <li>
                <B>Walk through</B> shows one step at a time, the choices taken so far, and <B>Along this path</B>: every consequence, change and bug the chosen path brings, with a <B>To fix</B> panel counting them by difficulty and by impact.{' '}
                <B>Flow</B> draws the tree as a diagram, with each option as a labelled arrow and the path taken so far highlighted; click a step to see it below, or open it
                full screen with the step beside it. <B>Map</B> lists every step as an outline.
              </li>
              <li>
                <B>Copy path</B> copies the choices made, the options not taken, and every consequence, change and bug along the way as Markdown, with a link back to the tree.
                Paste it to an AI agent to look into that path, or into a ticket.
              </li>
              <li>Mistakes, such as an option leading to a step that doesn't exist, are listed under the tree. The rest of it still works.</li>
            </ul>
            <Sub>Try it</Sub>
            <p>
              This tree is made up; its code and tickets are not real. Choose <B>Retry automatically</B>, then <B>Up to 3 times with back-off</B>, and look at <B>To fix</B> under
              the step. Try <B>Flow</B> and <B>Copy path</B> too.
            </p>
            <SampleTree />
            <details className="guide-source">
              <summary>The YAML behind it</summary>
              <pre>
                <code>{'```decision-tree\n' + sampleTree + '```'}</code>
              </pre>
            </details>
            <Sub>Writing a good one</Sub>
            <ol>
              <li>
                <B>One open question,</B> as the title. Read what the team already knows about it first.
              </li>
              <li>
                <B>Two to four options per decision,</B> that exclude each other, labelled as actions in a few words. Put the trade-off in the option's <code>note</code>, and
                include the options you'd reject, so readers see why.
              </li>
              <li>
                <B>Two to four levels deep,</B> ending at outcomes concrete enough to build. Past about 15 steps, split it into several trees. When two paths reach the same
                question, point both at one step.
              </li>
              <li>
                <B>Consequences are things people would notice</B> (guests, staff, operations, cost), one to three per step.
              </li>
              <li>
                <B>Changes point at real code or pages,</B> one piece of work each. Never guess a path: if you don't know where the code is, write the change as text and say so.
              </li>
              <li>
                <B>Bugs are specific</B> ("the guest pays again while retries continue"), with a severity, and a link to the ticket when there is one.
              </li>
              <li>
                <B>Rate every change and bug,</B> the same way across the tree. Difficulty: low is under a day, medium a few days or some unknowns, high a week or more, several
                teams or big unknowns. Impact: low is one file or screen, medium one module or service, high shared or core code, data or several services. Ratings are what
                make two paths comparable in <B>To fix</B>.
              </li>
              <li>
                <B>Put each change or bug where it first becomes necessary;</B> work every path shares goes on the step they share.
              </li>
            </ol>
            <Sub>With an AI agent</Sub>
            <ul>
              <li>
                Agents connected to SeeAlso get this format and these guidelines from the <code>block_formats</code> tool, which the server's instructions and the writing
                tools point them to. When they save a tree, they're told about mistakes and unrated changes and bugs, so they can fix them.
              </li>
              <li>
                Two MCP prompts start the work with the guidelines attached. In Claude Code they're slash commands: <code>/mcp__seealso__decision_tree</code> asks for a
                question and where to put the tree (a new Scratchpad note by default), and <code>/mcp__seealso__investigate_decision_path</code> takes a path from{' '}
                <B>Copy path</B> and checks its changes and bugs against the code. The command's name starts with the name you gave the server.
              </li>
              <li>Or just ask: "Write a decision tree in the Scratchpad for how we should retry failed card payments."</li>
            </ul>
          </>
        ),
      },
      {
        id: 'files',
        title: 'Files, video and API docs',
        icon: <FileText size={18} />,
        setup: 'on',
        lead: 'PDFs, Word, spreadsheets, videos and API specs, shown in the page.',
        keywords: 'pdf word docx excel xlsx csv video upload large file openapi swagger asyncapi protobuf api reference download zip export',
        body: (
          <>
            <ul>
              <li>PDFs show page by page, Word documents as a page, spreadsheets as tables with a tab per sheet. Their text is searchable.</li>
              <li>Videos play in the page. Videos and files over 5 MB are kept in the large-file store, not in git itself.</li>
              <li>
                OpenAPI (and Swagger 2) and AsyncAPI files show as an API reference; Protobuf files as tables of services and messages. Upload the spec into a folder and open
                it.
              </li>
              <li>
                <B>Download</B> on a page saves its Markdown, on a file the file itself. A folder downloads as a zip, with everything inside it: use <B>Download</B> on the
                folder&rsquo;s page, or <B>Download as zip</B> in its <B>⋯</B> menu in the sidebar (where <B>Download all pages</B> is in the menu of the empty space). Anyone
                who can read the workspace can download.
              </li>
            </ul>
            <Turn>
              <p>
                It works as it is: large files go to a folder on the server's disk. For an S3-compatible bucket instead, whoever runs SeeAlso sets the{' '}
                <code>SEEALSO_S3_*</code> variables. <code>SEEALSO_MAX_UPLOAD_MB</code> sets the largest upload (2 GB by default).
              </p>
            </Turn>
          </>
        ),
      },
      {
        id: 'artifacts',
        title: 'Artifacts and prototypes',
        icon: <AppWindow size={18} />,
        setup: 'on',
        lead: 'HTML pages and React components, like the prototypes Claude makes, running in the page.',
        keywords: 'artifact prototype poc mockup html react jsx tsx claude app demo tailwind',
        body: (
          <ul>
            <li>
              Save an <code>.html</code> file, or a React component as <code>.jsx</code> or <code>.tsx</code> with a default export, in any folder. Opening it runs it; the
              code is under <B>Source</B>.
            </li>
            <li>
              React components can use Tailwind classes, any npm package (loaded from esm.sh), and the <code>@/components/ui/…</code> components Claude&rsquo;s artifacts use.
            </li>
            <li>
              <B>Phone</B> shows it at a phone&rsquo;s width, <B>Desktop</B> at full width; there are also buttons to run it again and to go full screen. Links inside it do
              not open, and pictures from other websites do not show.
            </li>
            <li>
              Nothing runs until you choose <B>Run</B>. It runs in a sandbox: it cannot see SeeAlso, your sign-in or other pages, loads code and pictures only from a few
              public CDNs, and cannot open windows. Never type a password into one. History, comments and proposals work as for any file.
            </li>
            <li>
              An artifact can also go inside a page or a Scratchpad note: a code block whose language is <code>artifact-html</code>, <code>artifact-react</code> or{' '}
              <code>artifact-tsx</code> runs in place once you choose <B>Run</B>, with its code under <B>Code</B>. Agents can make one there for you.
            </li>
            <li>
              Under each React artifact, <B>Download as an HTML page</B> saves a page that runs it when opened in a browser, loading React and its packages from the CDNs. A
              block also downloads as its code.
            </li>
          </ul>
        ),
      },
      {
        id: 'scratchpad',
        title: 'Scratchpad',
        icon: <NotebookPen size={18} />,
        setup: 'on',
        lead: 'Notes and plans that are not official yet, written together without saving.',
        keywords: 'scratch notes draft brainstorm plan move to pages folder organize sort',
        body: (
          <>
            <ol>
              <li>
                Under the pages in the sidebar, use <B>+</B> (or <B>New note</B> on the Scratchpad page) and give the note a title.
              </li>
              <li>
                Write. Everything is kept as you type, and others can write in it at the same time. Anyone who can open the workspace can do this, viewers too.
              </li>
              <li>
                A note opens for reading; <B>Edit</B> (or <B>Edit with them</B>) opens the editor and <B>Done</B> goes back.
              </li>
              <li>
                Sort notes into folders: make one with the folder button beside <B>+</B>, then drag notes onto it or use <B>Move to folder…</B>. A folder&rsquo;s{' '}
                <B>⋯</B> menu adds a note or a folder inside it, renames it, or deletes it once it is empty.
              </li>
              <li>
                When it is ready, an editor chooses <B>Move to pages…</B>, picks a folder and a file name, and it becomes a page with a history (or a proposal where the folder
                is reviewed).
              </li>
            </ol>
            <p>
              Agents connected over MCP can read the Scratchpad, and with a token of scope <em>write</em> start and change notes, including prototypes as artifact blocks.
              They wait while someone is writing in the note.
            </p>
            <p>
              <B>Download</B> on a note saves it as a Markdown file; <B>Download all</B> on the Scratchpad page, or <B>Download as zip</B> in a folder&rsquo;s menu, saves the
              notes as Markdown files in their folders.
            </p>
            <Tip>Scratchpad notes have no history and are not searched. Move anything that matters to the pages.</Tip>
          </>
        ),
      },
    ],
  },
  {
    title: 'Working together',
    topics: [
      {
        id: 'comments',
        title: 'Comments',
        icon: <MessageSquare size={18} />,
        setup: 'on',
        lead: 'Discuss a passage, a whole page or a proposal.',
        keywords: 'comment thread reply resolve discuss feedback mention @ notify bell',
        body: (
          <ul>
            <li>
              Select text on a page and choose <B>Comment</B>. The passage is highlighted, with an icon in the margin.
            </li>
            <li>
              <B>Comments</B> at the top of the page lists every thread, and comments on the whole page.
            </li>
            <li>Reply, resolve and reopen threads. A thread follows its passage as the page changes, and says so if the passage is gone.</li>
            <li>
              Type <B>@</B> and pick a name to mention someone who can open the workspace. The thread shows in their bell, marked <B>mentioned you</B>, even if they
              never wrote in it.
            </li>
            <li>Anyone who can read the workspace can comment.</li>
          </ul>
        ),
      },
      {
        id: 'review',
        title: 'Review and proposals',
        icon: <ShieldCheck size={18} />,
        setup: 'workspace-admin',
        lead: 'Changes to chosen folders wait for a reviewer’s approval.',
        keywords: 'reviewers approve accept propose proposal codeowners request changes policy',
        body: (
          <>
            <p>
              In a reviewed folder, <B>Save</B> becomes <B>Propose</B>: the page stays as it is, and the change waits under <B>Proposals</B>. Reviewers see it in their
              Inbox, can comment and ask for changes, and choose <B>Approve and accept</B>. Anyone can also choose to propose a change anywhere.
            </p>
            <p>The rule holds for every way in: the browser, git pushes and agents.</p>
            <Turn>
              <p>
                <B>Settings › Review</B> lists folders (or patterns) and the people who approve changes to them, one per line, like GitHub's CODEOWNERS:
              </p>
              <pre>
                <code>{`/policies/      hr-lead@example.com ana@example.com
*.proto         platform-lead@example.com`}</code>
              </pre>
              <p>The last matching line wins. Workspace administrators can always approve.</p>
            </Turn>
          </>
        ),
      },
      {
        id: 'inbox',
        title: 'Inbox and live updates',
        icon: <Inbox size={18} />,
        setup: 'on',
        lead: 'What is waiting for you, and pages that keep themselves current.',
        keywords: 'inbox bell notifications live update presence who changed',
        body: (
          <ul>
            <li>
              The <B>Inbox</B> bell lists proposals waiting for your approval and replies in threads you took part in. There is no email.
            </li>
            <li>An open page follows changes saved elsewhere, by a person, a git push or an AI agent, and says who changed it.</li>
            <li>The faces in the top bar are the people reading the same workspace now.</li>
          </ul>
        ),
      },
      {
        id: 'history',
        title: 'History and restoring',
        icon: <History size={18} />,
        setup: 'on',
        lead: 'Every save is a version you can read, compare and restore.',
        keywords: 'history versions diff compare restore undo who changed byline',
        body: (
          <ul>
            <li>Under each page's title: who created it, who changed it last and when.</li>
            <li>
              <B>History</B> lists every version. A change is shown as the page reads, with words added and removed marked; switch from <B>As the page reads</B> to <B>Markdown</B> to see the lines.
            </li>
            <li>
              Open an old version to read it, and <B>Restore this version</B> to make it current again (as a new version; nothing is lost).
            </li>
          </ul>
        ),
      },
    ],
  },
  {
    title: 'Designs and other sources',
    topics: [
      {
        id: 'figma',
        title: 'Figma designs in a page',
        icon: <LayoutTemplate size={18} />,
        setup: 'on',
        lead: 'Show a live Figma design, prototype or FigJam board inside a page.',
        keywords: 'figma embed design prototype figjam board slides',
        body: (
          <>
            <ul>
              <li>
                In the editor, choose <B>Figma design</B> and paste the link. Or put a Figma link on a line of its own in Markdown.
              </li>
              <li>A Figma link inside a sentence stays a link.</li>
              <li>Readers need access to the file in Figma; Figma asks them to sign in if it is not public.</li>
            </ul>
            <Turn>
              <p>
                On by default. Whoever runs SeeAlso can turn embeds off with <code>SEEALSO_FIGMA_EMBEDS=false</code>; links then show as plain links.
              </p>
            </Turn>
          </>
        ),
      },
      {
        id: 'pinned-designs',
        title: 'Pinned designs',
        icon: <Pin size={18} />,
        setup: 'on',
        lead: 'Record which version of a design was agreed for a piece of work, and what is not part of it.',
        keywords: 'figma pin version agreed scope out of scope frames pictures designer handoff',
        body: (
          <>
            <p>
              Figma files keep changing, often under several links, and soon show things nobody planned to build yet. A pin keeps the agreed version, with pictures, in the
              page.
            </p>
            <ol>
              <li>
                <b>Designer:</b> in Figma, name the agreed version in the version history. Right-click it and choose <B>Copy link</B>. Export the frames that are part of
                this work (PNG at 2× works well).
              </li>
              <li>
                <b>Editor:</b> open the page for the work and choose the <B>Pin a Figma design</B> button (<Pin size={13} />) in the page's header.
              </li>
              <li>
                Give it a title, paste the version link and type the version's name as the designer named it. The dialog warns if the link has no version in it, or if the
                same Figma file is pinned on another page at another version.
              </li>
              <li>
                <B>Add pictures</B> for the frames, one each. They are named after their files; rename them if needed.
              </li>
              <li>
                Under <B>Not part of this work</B>, list what the design shows that should not be built now. Add notes if useful, then <B>Pin</B>.
              </li>
            </ol>
            <p>
              The page shows the pin as a card. <B>Compare with the latest design</B> opens the live design beside it. When a later version is agreed, choose{' '}
              <B>Update pin</B>, change the version and pictures, and save: the move is its own entry in the page's history.
            </p>
            <Tip>
              The pictures are the reference, not the link: Figma version links only open for people who can edit the file. AI agents read the pin too, look at the pictures
              and leave out what is out of scope.
            </Tip>
          </>
        ),
      },
      {
        id: 'google-docs',
        title: 'Google Docs',
        icon: <FileText size={18} />,
        setup: 'server-admin',
        lead: 'Keep a searchable copy of a Google Doc among your pages.',
        keywords: 'google docs drive link copy import',
        body: (
          <>
            <ol>
              <li>
                Open the <B>⋯</B> menu of a folder and choose <B>Link a Google Doc…</B>, then paste the Doc's address. Google asks once for permission to read your Drive
                files.
              </li>
              <li>
                A Markdown copy appears in the folder and is refreshed every few minutes. Keep editing the Doc in Google Docs; the copy cannot be edited here.
              </li>
              <li>
                If the person who linked it loses access, the page says so, and anyone who can edit chooses <B>Use my access</B>.
              </li>
            </ol>
            <Turn>
              <p>
                Needs Google sign-in on the server (<code>SEEALSO_GOOGLE_CLIENT_ID</code> and <code>SEEALSO_GOOGLE_CLIENT_SECRET</code>). The first person to link a Doc is asked by Google to
                let SeeAlso read their Drive files (read only). <code>SEEALSO_GOOGLE_REFRESH</code> sets how often copies are checked.
              </p>
            </Turn>
          </>
        ),
      },
    ],
  },
  {
    title: 'Code and AI agents',
    topics: [
      {
        id: 'summaries',
        title: 'Summaries',
        icon: <CheckCircle2 size={18} />,
        setup: 'on',
        lead: 'A few sentences per page, read first by people and agents.',
        keywords: 'summary stale out of date dot blue amber overview llms.txt',
        body: (
          <>
            <ul>
              <li>
                Above each page is its summary, or a note that it has none. Choose <B>Add a summary</B> or <B>Review summary</B> to write or confirm it.
              </li>
              <li>
                The dot after each page in the list: <span className="guide-dot blue" /> has a summary, <span className="guide-dot amber" /> may be out of date (the text
                changed since), <span className="guide-dot ring" /> has none.
              </li>
              <li>Agents must give a summary whenever they write a page, and start from the list of all summaries.</li>
              <li>
                Agents get the exact format of decision trees, artifacts and pinned designs from the <code>block_formats</code> tool. When they save a decision tree with
                mistakes or unrated changes and bugs, they are told, so they can fix it.
              </li>
            </ul>
            <Tip>Two to four sentences: what the page covers and who it is for. Business pages need one as much as technical ones.</Tip>
          </>
        ),
      },
      {
        id: 'agents',
        title: 'Connecting an AI agent (MCP)',
        icon: <Bot size={18} />,
        setup: 'on',
        lead: 'Let Claude and other agents read, search and write pages, safely.',
        keywords: 'mcp claude agent ai token scope read propose write cursor',
        body: (
          <>
            <ol>
              <li>
                In <B>Settings › Access tokens</B>, create a token and choose what it may do:
                <ul>
                  <li>
                    <b>Read only</b>: read and search.
                  </li>
                  <li>
                    <b>Read, and propose changes for review</b>: changes wait as a proposal until a person accepts them. A good start.
                  </li>
                  <li>
                    <b>Write</b>: changes are saved directly as you, except in reviewed folders.
                  </li>
                </ul>
              </li>
              <li>
                <B>Settings › Connect an agent (MCP)</B> shows the address, the command for Claude Code and the configuration for other agents, with your new token filled in.
              </li>
              <li>Ask the agent about your docs, or to update them as part of its work. Its changes show as made “through an AI agent”.</li>
            </ol>
            <Tip>The token is shown once. Treat it like a password, and delete it in Settings when it is no longer needed.</Tip>
          </>
        ),
      },
      {
        id: 'code-links',
        title: 'Pages linked to code and services',
        icon: <Code2 size={18} />,
        setup: 'workspace-admin',
        lead: 'Pages that describe code are flagged when that code changes. Optional: most pages need none of it.',
        keywords: 'covers provides consumes code repository webhook push out of date service api event dependency docs_for_paths',
        body: (
          <>
            <ol>
              <li>
                On a page about code, choose the <B>Link to code or services</B> button (<Code2 size={13} />) in the page's header.
              </li>
              <li>
                <b>Code it describes:</b> one per line, a repository name, a colon and a file, a folder ending in <code>/</code>, or a pattern:{' '}
                <code>billing-api:services/billing/</code>.
              </li>
              <li>
                <b>Provides:</b> the APIs, events or queues the service offers, by name: <code>event:invoice.created</code>.
              </li>
              <li>
                <b>Uses:</b> the ones it depends on. A QA plan or a product decision can list what it depends on too.
              </li>
            </ol>
            <p>
              When a push changes covered code, the page lists the commits it has not caught up with and the page list marks it. Update the page, or choose{' '}
              <B>Still accurate</B>. Agents call <code>docs_for_paths</code> before changing code and get the right pages, and the pages of services that use what they are
              changing.
            </p>
            <Turn>
              <ol>
                <li>
                  A workspace administrator opens <B>Settings › Code repositories</B>, enters the repository's name and branch, and chooses <B>Add repository</B>.
                </li>
                <li>Copy the webhook address and secret shown (the secret is shown once).</li>
                <li>
                  In GitHub: the repository's <i>Settings › Webhooks › Add webhook</i>, the address, content type <code>application/json</code>, the secret, and “Just the push
                  event”. In GitLab: <i>Settings › Webhooks</i>, the address, the secret as the secret token, and “Push events”. Anything else (CodeCommit, Bitbucket, a CI job) posts the changed files with{' '}
                  <code>curl</code>, as shown in Settings.
                </li>
              </ol>
            </Turn>
          </>
        ),
      },
      {
        id: 'pr-check',
        title: 'Pull request check',
        icon: <GitPullRequest size={18} />,
        setup: 'workspace-admin',
        lead: 'A comment on each pull request listing the pages and services it affects.',
        keywords: 'pull request pr check github actions ci comment review',
        body: (
          <>
            <p>
              The comment lists the pages that describe the changed code, and for each API or event the change touches, the pages that use it: other services, QA plans,
              decisions. It updates on later pushes and never blocks a merge.
            </p>
            <Turn>
              <ol>
                <li>
                  Add the repository first (see <a href="#code-links">Pages linked to code</a>).
                </li>
                <li>
                  Under it in <B>Settings › Code repositories</B>, open <B>Pull request check</B> and copy the workflow into{' '}
                  <code>.github/workflows/seealso-docs.yml</code> in the repository.
                </li>
                <li>
                  In GitHub, add the secret as an Actions secret named <code>SEEALSO_SECRET</code>.
                </li>
              </ol>
              <p>Other CI systems post the changed paths to the check address and get the comment back as Markdown.</p>
            </Turn>
          </>
        ),
      },
      {
        id: 'git',
        title: 'Git, local editing and GitHub sync',
        icon: <GitBranch size={18} />,
        setup: 'on',
        lead: 'Every workspace is a git repository: clone it, edit locally, push.',
        keywords: 'git clone push pull local editor vscode github sync remote lfs',
        body: (
          <>
            <ul>
              <li>
                <B>Settings › Edit with your own tools</B> gives the clone command. Git asks for a user name (anything) and a password: an access token.
              </li>
              <li>Pushed changes appear in the browser at once. Reviewed folders still need review: push to a branch named <code>propose/…</code> instead.</li>
              <li>
                Install <a href="https://git-lfs.com">Git LFS</a> to get videos and large files themselves rather than small pointer files.
              </li>
            </ul>
            <Turn>
              <p>
                To keep a copy on GitHub (or another git host) in sync both ways, a workspace administrator opens <B>Settings › Sync with GitHub or another git host</B>,
                enters the repository address and an access token, and adds the webhook shown so changes made there arrive at once.
              </p>
            </Turn>
          </>
        ),
      },
    ],
  },
  {
    title: 'Running SeeAlso',
    topics: [
      {
        id: 'install',
        title: 'Installing and configuring',
        icon: <Server size={18} />,
        setup: 'server-admin',
        lead: 'One container, Postgres, and a few settings.',
        keywords: 'install deploy docker compose environment variables configuration admin google domain s3 kroki backup',
        body: (
          <>
            <ol>
              <li>
                Copy <code>deploy/.env.example</code> to <code>deploy/.env</code> and fill it in, then run <code>docker compose up -d --build</code> in <code>deploy/</code> (add{' '}
                <code>--profile kroki</code> for PlantUML and other diagrams). Caddy serves it over HTTPS.
              </li>
              <li>
                Set <code>SEEALSO_PUBLIC_URL</code> to the address people use, and set up sign-in (below).
              </li>
            </ol>
            <table className="guide-table">
              <thead>
                <tr>
                  <th>To…</th>
                  <th>Set</th>
                </tr>
              </thead>
              <tbody>
                <tr>
                  <td>Sign in with Google</td>
                  <td>
                    <code>SEEALSO_GOOGLE_CLIENT_ID</code>, <code>SEEALSO_GOOGLE_CLIENT_SECRET</code>; redirect URI <code>&lt;public URL&gt;/api/auth/google/callback</code>
                  </td>
                </tr>
                <tr>
                  <td>Only allow your company's accounts</td>
                  <td>
                    <code>SEEALSO_GOOGLE_DOMAIN</code>
                  </td>
                </tr>
                <tr>
                  <td>Name the administrators before anyone signs in</td>
                  <td>
                    <code>SEEALSO_ADMIN_EMAILS</code> (otherwise the first person to sign in is one)
                  </td>
                </tr>
                <tr>
                  <td>Store videos and large files in S3</td>
                  <td>
                    <code>SEEALSO_S3_ENDPOINT</code>, <code>_BUCKET</code>, <code>_REGION</code>, <code>_ACCESS_KEY</code>, <code>_SECRET_KEY</code>
                  </td>
                </tr>
                <tr>
                  <td>Draw PlantUML, DBML, C4…</td>
                  <td>
                    <code>SEEALSO_KROKI_URL</code>, with the <code>kroki</code> profile running
                  </td>
                </tr>
                <tr>
                  <td>Show Figma links as plain links</td>
                  <td>
                    <code>SEEALSO_FIGMA_EMBEDS=false</code>
                  </td>
                </tr>
                <tr>
                  <td>Hide the maker's credit on the landing page</td>
                  <td>
                    <code>SEEALSO_MAKER_CREDIT=false</code>
                  </td>
                </tr>
              </tbody>
            </table>
            <Tip>
              Back up the Postgres database, the data directory and the large-file bucket. The pages themselves are ordinary git repositories in the data directory.
            </Tip>
          </>
        ),
      },
      {
        id: 'workspace-setup',
        title: 'Setting up a new workspace',
        icon: <Settings2 size={18} />,
        setup: 'workspace-admin',
        lead: 'A checklist for the first day.',
        keywords: 'checklist first day setup onboarding new workspace',
        body: (
          <ol className="guide-checklist">
            <li>
              Create the workspace and add people in <B>Settings › People</B>; decide what everyone else who signs in may do.
            </li>
            <li>Make the top folders: for example Product, Engineering, QA, Decisions, How we work.</li>
            <li>
              Set reviewers for folders that need sign-off in <B>Settings › Review</B> (policies, decisions, API contracts).
            </li>
            <li>For engineering teams: add the code repositories and the pull request check.</li>
            <li>For AI-assisted teams: create a token that proposes changes and connect your agents.</li>
            <li>Write summaries for the most-read pages first.</li>
          </ol>
        ),
      },
    ],
  },
]

const allTopics = groups.flatMap(g => g.topics)

const textOf = (t: Topic) => `${t.title} ${t.lead} ${t.keywords ?? ''}`.toLowerCase()

export function GuidePage({ signedIn }: { signedIn: boolean }) {
  const [filter, setFilter] = useState('')
  const words = filter.toLowerCase().split(/\s+/).filter(Boolean)
  const shown = useMemo(() => new Set(allTopics.filter(t => words.every(w => textOf(t).includes(w))).map(t => t.id)), [filter]) // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    document.title = 'Guide · SeeAlso'
    // Opened at a topic, or sent to another one: go there.
    const go = () => {
      const id = decodeURIComponent(location.hash.slice(1))
      if (id) document.getElementById(id)?.scrollIntoView()
    }
    go()
    window.addEventListener('hashchange', go)
    return () => window.removeEventListener('hashchange', go)
  }, [])

  return (
    <div className="landing guide">
      <header className="landing-nav">
        <Link to="/about" className="landing-brand">
          <img src="/favicon.svg" alt="" width={28} height={28} /> SeeAlso
        </Link>
        <nav aria-label="Site">
          <Link to="/about">Overview</Link>
          <Link to="/guide" aria-current="page">
            Guide
          </Link>
        </nav>
        <div className="landing-nav-end">
          <ThemeMenu />
          {signedIn ? (
            <Link to="/" className="button primary">
              Open SeeAlso <ArrowRight size={16} />
            </Link>
          ) : (
            <Link to="/sign-in" className="button primary">
              Sign in <ArrowRight size={16} />
            </Link>
          )}
        </div>
      </header>

      <div className="guide-layout">
        <aside className="guide-toc" aria-label="Contents">
          <label className="guide-filter">
            <Search size={15} />
            <input type="search" style={{ paddingLeft: 32 }} placeholder="Find a feature" value={filter} onChange={e => setFilter(e.target.value)} aria-label="Find a feature" />
          </label>
          {groups.map(g => {
            const topics = g.topics.filter(t => shown.has(t.id))
            if (!topics.length) return null
            return (
              <div key={g.title} className="guide-toc-group">
                <p>{g.title}</p>
                <ul>
                  {topics.map(t => (
                    <li key={t.id}>
                      <a href={`#${t.id}`}>{t.title}</a>
                    </li>
                  ))}
                </ul>
              </div>
            )
          })}
        </aside>

        <main className="guide-main">
          <div className="guide-intro">
            <p className="landing-eyebrow">
              <Boxes size={14} /> Guide
            </p>
            <h1>How to use SeeAlso</h1>
            <p className="landing-lead">
              Each feature, what it is for, and how to use it. Features marked <span className="guide-badge setup-workspace-admin">set up</span> need a workspace
              administrator or whoever runs the server to turn them on first; the steps are included.
            </p>
            <ul className="guide-legend">
              {(Object.keys(setupWords) as Setup[]).map(s => (
                <li key={s}>
                  <span className={`guide-badge setup-${s}`}>{s === 'on' ? <CheckCircle2 size={12} /> : s === 'server-admin' ? <Server size={12} /> : <KeyRound size={12} />}</span>{' '}
                  {setupWords[s]}
                </li>
              ))}
            </ul>
          </div>

          {shown.size === 0 && <p className="muted">No feature matches “{filter}”.</p>}
          {groups.map(g => {
            const topics = g.topics.filter(t => shown.has(t.id))
            if (!topics.length) return null
            return (
              <section key={g.title} className="guide-group">
                <h2>{g.title}</h2>
                {topics.map(t => (
                  <article key={t.id} id={t.id} className="guide-topic">
                    <header>
                      <span className="guide-icon">{t.icon}</span>
                      <div>
                        <h3>
                          <a href={`#${t.id}`}>{t.title}</a>
                        </h3>
                        <p className="guide-lead">{t.lead}</p>
                      </div>
                      <span className={`guide-badge setup-${t.setup}`}>
                        {t.setup === 'on' ? <CheckCircle2 size={12} /> : t.setup === 'server-admin' ? <Server size={12} /> : <KeyRound size={12} />}
                        {t.setup === 'on' ? 'Ready' : t.setup === 'server-admin' ? 'Server setup' : 'Admin setup'}
                      </span>
                    </header>
                    <div className="guide-body">{t.body}</div>
                  </article>
                ))}
              </section>
            )
          })}
        </main>
      </div>
    </div>
  )
}
