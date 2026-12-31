/**
 * Keeps the page working while the browser translates it.
 * Browsers swap a text for an element with the translation, and React fails when it wants to change or remove a text that is gone.
 * This remembers what stands where a text was, and puts the text back as soon as it changes, for the browser to translate again.
 */
export function standTranslation() {
  const { removeChild, insertBefore } = Node.prototype
  const stands = new WeakMap<Node, Node>()

  /** The child of `parent` that is, holds or replaces this node. */
  const inPlace = (parent: Node, node: Node): Node | null => {
    let at: Node | null = stands.get(node) ?? node
    while (at && at.parentNode !== parent) at = at.parentNode
    return at
  }
  Node.prototype.removeChild = function <T extends Node>(this: Node, child: T) {
    const at = child.parentNode === this ? child : inPlace(this, child)
    if (at) removeChild.call(this, at)
    else if (!stands.has(child)) removeChild.call(this, child) // fails as it always does
    stands.delete(child)
    return child
  }
  Node.prototype.insertBefore = function <T extends Node>(this: Node, node: T, before: Node | null) {
    return insertBefore.call(this, node, before && before.parentNode !== this ? inPlace(this, before) : before) as T
  }

  const changed = new MutationObserver((records) => {
    for (const { target } of records) {
      const stand = stands.get(target)
      stands.delete(target)
      if (stand instanceof Element && stand.isConnected) stand.replaceWith(target)
    }
  })
  const isTranslation = (node: Node | null | undefined): node is Element => node?.nodeName === 'FONT'
  new MutationObserver((records) => {
    for (const { removedNodes, addedNodes, previousSibling, nextSibling } of records) {
      for (const text of removedNodes) {
        if (text.nodeType !== Node.TEXT_NODE || text.isConnected) continue
        const stand = [...addedNodes, previousSibling, nextSibling].find(isTranslation)
        if (!stand) continue
        stands.set(text, stand)
        changed.observe(text, { characterData: true })
      }
    }
  }).observe(document, { childList: true, subtree: true })
}
