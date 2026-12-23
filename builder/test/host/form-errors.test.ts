// @vitest-environment jsdom
/** Published forms: what is wrong with a field is written under that field (live/runtime.ts). */
import { afterEach, expect, it, vi } from 'vitest'

const answer = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
const wait = () => new Promise((r) => setTimeout(r))

afterEach(() => vi.unstubAllGlobals())

it('writes the text under the field, ties it to the field and takes it away again', async () => {
  document.body.innerHTML = `<div class="wb-page" data-wb-root><form data-wb-form action="/f">
    <div style="display:grid"><input name="name"><input name="email" aria-describedby="help"></div>
    <fieldset><legend>Topic</legend><label><input type="radio" name="topic" value="a">A</label><label><input type="radio" name="topic" value="b">B</label></fieldset>
    <button>Send</button><p data-wb-form-status></p></form></div>`
  vi.stubGlobal('CSS', { escape: (v: string) => v })
  const answers = [answer(422, { message: 'Please check the highlighted fields.', data: { fields: { email: 'invalid', topic: 'required' }, errors: { email: 'Please enter a valid email address.', topic: '<b>Please choose one.</b>' } } }), answer(200, { ok: true, message: 'Sent.' })]
  vi.stubGlobal('fetch', vi.fn(async () => answers.shift()!))
  await import('@/builder/live/runtime')
  await wait()
  const form = document.querySelector('form')!
  const send = async () => {
    form.dispatchEvent(new Event('submit', { cancelable: true, bubbles: true }))
    await wait()
    await wait()
  }
  await send()
  const email = form.querySelector<HTMLInputElement>('[name=email]')!
  const box = email.parentElement!
  expect(box.hasAttribute('data-wb-error-box')).toBe(true)
  expect(box.querySelector('[data-wb-error]')?.textContent).toBe('Please enter a valid email address.')
  expect(email.getAttribute('aria-describedby')).toBe(`help ${box.querySelector('[data-wb-error]')!.id}`)
  expect(document.activeElement).toBe(email)
  // The text is text, after the whole group of choices.
  expect(form.querySelector('fieldset')!.nextElementSibling?.textContent).toBe('<b>Please choose one.</b>')
  expect(form.querySelector('[name=name]')!.hasAttribute('aria-invalid')).toBe(false)

  await send()
  expect(form.querySelectorAll('[data-wb-error],[data-wb-error-box],[aria-invalid]')).toHaveLength(0)
  expect(email.getAttribute('aria-describedby')).toBe('help')
  expect(email.parentElement!.style.display).toBe('grid')
  expect(form.querySelector('[data-wb-form-status]')!.textContent).toBe('Sent.')
})
