// These selectors refer to the static desktop shell and its two templates.
export const $ = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T
export function elements(root: HTMLElement) {
  return <T extends HTMLElement = HTMLElement>(selector: string) => root.querySelector<T>(selector)!
}
export type Find = ReturnType<typeof elements>
