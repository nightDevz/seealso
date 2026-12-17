// The front door for people who are not signed in: what SeeAlso is, the
// problems it solves, and a way in. Everything said here is built.
import { useEffect, useState } from 'react'
import {
  AlertTriangle,
  ArrowRight,
  Bot,
  Check,
  ClipboardCheck,
  ExternalLink,
  Code2,
  FileStack,
  GitBranch,
  GitPullRequest,
  Lightbulb,
  Network,
  NotebookPen,
  Server,
  ShieldCheck,
  Sparkles,
  Users,
  Workflow,
} from 'lucide-react'
import { api } from '../api'
import { maker } from '../maker'
import { Link } from '../router'
import { ThemeMenu } from '../components/ThemeMenu'

const problems = [
  {
    icon: AlertTriangle,
    title: 'Docs go stale without anyone noticing',
    text: 'The code changed last sprint. The page that explains it did not, and nobody can tell which pages are now wrong.',
  },
  {
    icon: Network,
    title: 'Knowledge falls between services',
    text: 'Who consumes this event? Which QA plan tests this API? In a system of many services, the answer lives in someone’s head.',
  },
  {
    icon: Bot,
    title: 'AI agents change code without context',
    text: 'Agents either never read the docs, or read all of them and fill their context. Either way, they don’t know what their change affects.',
  },
  {
    icon: GitPullRequest,
    title: 'Docs impact is found after release',
    text: 'A breaking change to a contract is noticed when a consumer fails, not in the pull request that caused it.',
  },
  {
    icon: Users,
    title: 'Two places for the truth',
    text: 'Product and QA write in a wiki; engineers write Markdown in their repos. Neither side reads the other’s, and both drift.',
  },
  {
    icon: ShieldCheck,
    title: 'Important pages change unreviewed',
    text: 'A policy or a runbook is edited directly, by a person or an agent, and nobody approved it.',
  },
]

const features = [
  {
    icon: Bot,
    title: 'Built for AI agents',
    text: 'An MCP server with 31 tools. Agents start from an overview of every page’s summary, read only the sections they need, and must write a summary with every change. Tokens can limit an agent to proposing changes for review.',
  },
  {
    icon: Code2,
    title: 'Docs that know their code',
    text: 'A page lists the code it describes. When a push changes that code, the page is marked with the commits it has not caught up with, for people and for agents.',
  },
  {
    icon: Network,
    title: 'Who depends on what',
    text: 'Pages record the APIs and events their service provides and consumes. Change a provider, and SeeAlso lists every service, QA plan and decision that depends on it.',
  },
  {
    icon: GitPullRequest,
    title: 'A check on every pull request',
    text: 'A comment on each pull request lists the pages that describe the changed code and the consumers of what it changes, before it is merged.',
  },
  {
    icon: Users,
    title: 'Write together, live',
    text: 'Several people edit one page at once, with a rich editor or Markdown. Comment on any passage, with an icon in the margin where threads are.',
  },
  {
    icon: GitBranch,
    title: 'Git underneath',
    text: 'Every save is a commit. Clone the docs, edit in your own editor, push. Two-way sync with GitHub or any git host. Any version can be read or restored.',
  },
  {
    icon: ShieldCheck,
    title: 'Review where it matters',
    text: 'Folders can need a reviewer’s approval, written like CODEOWNERS. The rule holds for the browser, for git pushes and for agents alike.',
  },
  {
    icon: FileStack,
    title: 'Everything on one page',
    text: 'Mermaid, PlantUML and D2 diagrams, live Figma designs, OpenAPI, AsyncAPI and Protobuf references, PDFs, Word and Excel files, videos, and Google Docs kept as copies.',
  },
  {
    icon: NotebookPen,
    title: 'A Scratchpad for what is not decided yet',
    text: 'Plans and drafts the whole team can write in, with no Save button. When one is ready, it moves into the pages, with history and review.',
  },
]

const roles = [
  { icon: Lightbulb, who: 'Product owners', text: 'Decisions and specs, reviewed and versioned, that say which APIs they depend on, so a change to one points back at the decision.' },
  { icon: ClipboardCheck, who: 'QA', text: 'Test plans that list the interfaces they cover, and show up in every pull request that changes one of them.' },
  { icon: Code2, who: 'Engineers', text: 'Markdown in git, from their own editor, linked to the services it describes and checked in their pull requests.' },
  { icon: Bot, who: 'AI agents', text: 'One MCP connection that hands them the right pages first, the consumers of what they change, and a place to propose updates.' },
]

const steps = [
  { title: 'The agent asks first', text: 'Before editing, it calls docs_for_paths with the files it will change, and gets the pages that describe them and the services that consume them.' },
  { title: 'It reads what matters', text: 'Summaries tell it which pages to open; it reads only the sections it needs, so its context goes to the work.' },
  { title: 'Code and docs change together', text: 'It updates the pages its change makes wrong, with a new summary, straight away or as a proposal for a person to approve.' },
  { title: 'The pull request shows the impact', text: 'Reviewers see which pages and which consumers the change touches before they merge, in one comment.' },
  { title: 'Nothing slips through', text: 'If a push still changes code a page describes, the page is marked until someone updates it or confirms it holds.' },
]

/** A small picture of the product, drawn with HTML so it follows the theme. */
function HeroPicture() {
  return (
    <div className="landing-shot" aria-hidden>
      <div className="shot-window">
        <div className="shot-bar">
          <span />
          <span />
          <span />
          <em>Billing service</em>
        </div>
        <div className="shot-body">
          <div className="shot-nav">
            <b>Pages</b>
            <i className="on">Billing service</i>
            <i>Orders service</i>
            <i>Invoice test plan</i>
            <i>Pricing decision</i>
            <i>Runbooks</i>
          </div>
          <div className="shot-page">
            <div className="shot-summary">
              <b>Summary</b>
              How invoices are made and paid, the events billing publishes, and who relies on them.
            </div>
            <div className="shot-code">
              <b>Code and services</b>
              <span>
                <code>billing-api:services/billing/</code>
              </span>
              <span>
                ↗ <code>event:invoice.created</code> used by <u>Orders service</u>, <u>Invoice test plan</u>
              </span>
              <span className="shot-warn">⚠ The code changed after this page was last updated · a1f3c9e “Round invoice totals”</span>
            </div>
            <div className="shot-lines">
              <i />
              <i />
              <i className="short" />
            </div>
          </div>
        </div>
      </div>
      <div className="shot-pr">
        <div className="shot-pr-head">
          <GitPullRequest size={14} /> Documentation this change may affect
        </div>
        <p>
          <b>1 page</b> describes code this pull request changes:
          <br />
          <u>Billing service</u>
        </p>
        <p>
          <code>event:invoice.created</code> is used by
          <br />
          <u>Orders service</u> (orders) · <u>Invoice test plan</u>
        </p>
      </div>
      <div className="shot-agent">
        <span className="shot-prompt">agent</span> docs_for_paths
        <br />
        &nbsp;&nbsp;services/billing/events/created.go
        <br />
        <span className="shot-ok">→ 1 page · 1 interface · 2 consumers</span>
      </div>
    </div>
  )
}

const initials = (name: string) =>
  name
    .split(/\s+/)
    .filter(Boolean)
    .map(w => w[0])
    .slice(0, 2)
    .join('')
    .toUpperCase()

/** Who made SeeAlso and why, unless the installation turned the credit off. */
function MakerSection() {
  return (
    <section className="landing-section landing-maker" aria-labelledby="maker-title">
      <div className="maker-card">
        <span className="maker-avatar" aria-hidden>
          {initials(maker.name)}
        </span>
        <div>
          <p className="landing-kicker">Why I built this</p>
          <h2 id="maker-title">
            {maker.name}
            <span>{maker.role}</span>
          </h2>
          {maker.why.map(p => (
            <p key={p}>{p}</p>
          ))}
          {maker.links.length > 0 && (
            <p className="maker-links">
              {maker.links.map(l => (
                <a key={l.href} href={l.href} className="button" target="_blank" rel="noreferrer">
                  {l.label} <ExternalLink size={14} />
                </a>
              ))}
            </p>
          )}
        </div>
      </div>
    </section>
  )
}

export function LandingPage({ signedIn }: { signedIn: boolean }) {
  // Hidden until the server says whether to show it, so an installation that turned it off never shows it.
  const [credit, setCredit] = useState(false)
  useEffect(() => {
    document.title = 'SeeAlso: documentation that keeps up with your code and your agents'
    api.authConfig().then(
      c => setCredit(c.maker_credit === true),
      () => {},
    )
  }, [])
  const enter = signedIn ? (
    <Link to="/" className="button primary">
      Open SeeAlso <ArrowRight size={16} />
    </Link>
  ) : (
    <Link to="/sign-in" className="button primary">
      Sign in <ArrowRight size={16} />
    </Link>
  )
  return (
    <div className="landing">
      <header className="landing-nav">
        <a href="#top" className="landing-brand">
          <img src="/favicon.svg" alt="" width={28} height={28} /> SeeAlso
        </a>
        <nav aria-label="Sections">
          <a href="#problems">Problems</a>
          <a href="#features">Features</a>
          <a href="#agents">For AI teams</a>
          <a href="#teams">For everyone</a>
          <Link to="/guide">Guide</Link>
        </nav>
        <div className="landing-nav-end">
          <ThemeMenu />
          {enter}
        </div>
      </header>

      <main id="top">
        <section className="landing-hero">
          <div className="landing-hero-text">
            <p className="landing-eyebrow">
              <Sparkles size={14} /> Documentation for teams that build with AI
            </p>
            <h1>
              Docs that keep up with your code <span>and your agents.</span>
            </h1>
            <p className="landing-lead">
              SeeAlso is where your whole team writes documentation together, kept in git, read first by AI agents, and flagged the moment the code it describes changes.
              Every pull request shows which pages and which services it affects, before it is merged.
            </p>
            <div className="landing-ctas">
              {enter}
              <a href="#agents" className="button">
                See how it works
              </a>
            </div>
            <ul className="landing-ticks">
              <li>
                <Check size={15} /> Self-hosted
              </li>
              <li>
                <Check size={15} /> Plain Markdown in git
              </li>
              <li>
                <Check size={15} /> MCP for Claude and other agents
              </li>
            </ul>
          </div>
          <HeroPicture />
        </section>

        <section id="problems" className="landing-section">
          <p className="landing-kicker">The problem</p>
          <h2>Documentation breaks quietly, and AI makes it break faster</h2>
          <p className="landing-sub">When agents write a good share of the code, changes land faster than anyone can update the docs. These are the bottlenecks SeeAlso is built to remove.</p>
          <div className="landing-grid three">
            {problems.map(p => (
              <article key={p.title} className="landing-card problem">
                <p.icon size={20} />
                <h3>{p.title}</h3>
                <p>{p.text}</p>
              </article>
            ))}
          </div>
        </section>

        <section id="features" className="landing-section">
          <p className="landing-kicker">What you get</p>
          <h2>One place for what your team knows, connected to the code</h2>
          <p className="landing-sub">The editing experience of a wiki, the history and review of git, and links from every page to the code and services it describes.</p>
          <div className="landing-grid three">
            {features.map(f => (
              <article key={f.title} className="landing-card">
                <span className="landing-icon">
                  <f.icon size={20} />
                </span>
                <h3>{f.title}</h3>
                <p>{f.text}</p>
              </article>
            ))}
          </div>
        </section>

        <section id="agents" className="landing-section landing-band">
          <p className="landing-kicker">For AI-driven development</p>
          <h2>From “the agent changed it” to “the agent knew what it affected”</h2>
          <p className="landing-sub">What happens when a coding agent works on a service, with SeeAlso connected over MCP and the pull request check in CI.</p>
          <ol className="landing-steps">
            {steps.map((s, i) => (
              <li key={s.title}>
                <span className="landing-step-n">{i + 1}</span>
                <div>
                  <h3>{s.title}</h3>
                  <p>{s.text}</p>
                </div>
              </li>
            ))}
          </ol>
          <div className="landing-code">
            <div className="landing-code-head">
              <Workflow size={14} /> A page’s front matter
            </div>
            <pre>{`---
summary: How invoices are made and paid, and the events billing publishes.
covers:
  - billing-api:services/billing/
provides:
  - event:invoice.created billing-api:services/billing/events/
  - api:billing/invoices
consumes:
  - event:order.placed
---`}</pre>
          </div>
        </section>

        <section id="teams" className="landing-section">
          <p className="landing-kicker">For everyone</p>
          <h2>Not only for engineers</h2>
          <p className="landing-sub">
            Most pages describe no code at all, and need nothing more than a title and text. Decisions, QA plans and team practices are first-class, and can still say what
            they depend on.
          </p>
          <div className="landing-grid four">
            {roles.map(r => (
              <article key={r.who} className="landing-card role">
                <span className="landing-icon">
                  <r.icon size={20} />
                </span>
                <h3>{r.who}</h3>
                <p>{r.text}</p>
              </article>
            ))}
          </div>
        </section>

        <section className="landing-section landing-own">
          <Server size={22} />
          <div>
            <h3>Yours to run</h3>
            <p>
              One container with Postgres and any S3-compatible store. Your documentation is a git repository you can clone at any time. Sign in with Google, limited to your
              domain if you like, and decide who is an administrator before the first person signs in.
            </p>
          </div>
        </section>

        {credit && <MakerSection />}

        <section className="landing-final">
          <h2>Your docs, current. Your agents, informed.</h2>
          <p>Bring your team’s knowledge into one place that keeps up with the code.</p>
          {enter}
        </section>
      </main>

      <footer className="landing-footer">
        <span>
          <img src="/favicon.svg" alt="" width={18} height={18} /> SeeAlso
        </span>
        <span className="muted">
          Documentation your whole team can write, with its history kept in git.
          {credit && (
            <>
              {' '}
              Designed and built by <strong className="maker-credit">{maker.name}</strong>.
            </>
          )}
        </span>
        <span className="landing-footer-links">
          <Link to="/guide">Guide</Link>
          {signedIn ? <Link to="/">Open SeeAlso</Link> : <Link to="/sign-in">Sign in</Link>}
        </span>
      </footer>
    </div>
  )
}
