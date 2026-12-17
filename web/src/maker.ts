// Who made SeeAlso, for the landing page. An installation can leave this out
// with SEEALSO_MAKER_CREDIT=false.
export const maker = {
  name: 'Mark Fernando',
  role: 'System Architecture, Software Engineering',
  /** Shown as buttons; leave out any you do not want. */
  links: [] as { label: 'GitHub' | 'LinkedIn' | 'Website' | 'Email'; href: string }[],
  /** "Why I built this", in the maker's own words: a few short paragraphs. */
  why: [
    'I kept running into the same problem: in teams where AI agents write a growing share of the code, across many services, the documentation falls behind without anyone noticing, and the agents change code without knowing what their change affects.',
    'SeeAlso is my answer. Every page knows which code it describes, the services record what they depend on, pull requests show the documentation they affect, and agents read the right pages before they change anything.',
    'It is an independent project, designed and built by me.',
  ],
}
