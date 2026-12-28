// What is wrong with a field stands under it, in our own words, and not in a bubble of the browser. data-rule: what the
// field takes, where that is more than anything at all.
const said = document.createElement('p')
said.className = 'err'
said.setAttribute('role', 'alert')
// Enter in a field comes as a click on the button too, before the form looks at its fields.
for (const type of ['click', 'input']) document.addEventListener(type, () => said.remove())
document.addEventListener('invalid', e => {
  e.preventDefault()
  const field = e.target as HTMLInputElement
  if (field !== field.form!.querySelector(':invalid')) return // one after another, as a browser does it
  said.textContent = field.dataset.rule ?? '不能为空'
  ;(field.closest('.row') ?? field).after(said)
  field.focus()
}, true)
