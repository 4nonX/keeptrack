// Puts the last look back before the first paint, so the page doesn't flash in other colours.
try {
  const { attributes = {}, pick = '' } = JSON.parse(localStorage.getItem('keeptrack-look') ?? '{}')
  for (const [name, value] of Object.entries(attributes)) document.documentElement.setAttribute(`data-${name}`, value)
  if (pick) document.documentElement.style.setProperty('--pick', pick)
} catch {
  // Without storage the page starts in the standard look and changes once the server answers.
}
