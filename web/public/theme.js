// Sets light or dark before the app draws, so the page does not flash the
// other one. The choice is kept in localStorage by src/theme.ts; "system"
// (or nothing) follows the computer's setting.
;(function () {
  var choice = null
  try {
    choice = localStorage.getItem('seealso.theme')
  } catch (e) {}
  var dark = choice === 'dark' || (choice !== 'light' && window.matchMedia('(prefers-color-scheme: dark)').matches)
  document.documentElement.dataset.theme = dark ? 'dark' : 'light'
})()
