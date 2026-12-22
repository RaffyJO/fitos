import type { ReactNode } from 'react'

/**
 * A deliberately small Markdown renderer for model output.
 *
 * It builds React elements and never sets innerHTML, so model output cannot
 * inject markup: an HTML tag in the text is displayed as text. The supported
 * subset is what a coaching answer actually uses — headings, bullet and numbered
 * lists, fenced code, bold, italic and inline code.
 */

export type Block =
  | { kind: 'heading'; level: number; text: string }
  | { kind: 'paragraph'; text: string }
  | { kind: 'bullets'; items: string[] }
  | { kind: 'ordered'; items: string[] }
  | { kind: 'code'; text: string }
  | { kind: 'rule' }

const headingPattern = /^(#{1,6})\s+(.*)$/
const bulletPattern = /^\s*[-*•]\s+(.*)$/
const orderedPattern = /^\s*\d+[.)]\s+(.*)$/
const rulePattern = /^\s*(---|\*\*\*|___)\s*$/

// parseBlocks turns model text into blocks. It is pure so it can be tested
// without a DOM.
export function parseBlocks(text: string): Block[] {
  const lines = text.replace(/\r\n/g, '\n').split('\n')
  const blocks: Block[] = []

  let paragraph: string[] = []
  let bullets: string[] = []
  let ordered: string[] = []

  const flushParagraph = () => {
    if (paragraph.length > 0) {
      blocks.push({ kind: 'paragraph', text: paragraph.join('\n') })
      paragraph = []
    }
  }
  const flushLists = () => {
    if (bullets.length > 0) {
      blocks.push({ kind: 'bullets', items: bullets })
      bullets = []
    }
    if (ordered.length > 0) {
      blocks.push({ kind: 'ordered', items: ordered })
      ordered = []
    }
  }
  const flushAll = () => {
    flushParagraph()
    flushLists()
  }

  for (let index = 0; index < lines.length; index++) {
    const line = lines[index] ?? ''

    // Fenced code: everything until the closing fence is literal.
    if (line.trimStart().startsWith('```')) {
      flushAll()
      const collected: string[] = []
      index++
      while (index < lines.length && !(lines[index] ?? '').trimStart().startsWith('```')) {
        collected.push(lines[index] ?? '')
        index++
      }
      blocks.push({ kind: 'code', text: collected.join('\n') })
      continue
    }

    if (line.trim() === '') {
      flushAll()
      continue
    }

    if (rulePattern.test(line)) {
      flushAll()
      blocks.push({ kind: 'rule' })
      continue
    }

    const heading = headingPattern.exec(line)
    if (heading) {
      flushAll()
      blocks.push({ kind: 'heading', level: (heading[1] ?? '#').length, text: heading[2] ?? '' })
      continue
    }

    const bullet = bulletPattern.exec(line)
    if (bullet) {
      flushParagraph()
      if (ordered.length > 0) {
        blocks.push({ kind: 'ordered', items: ordered })
        ordered = []
      }
      bullets.push(bullet[1] ?? '')
      continue
    }

    const numbered = orderedPattern.exec(line)
    if (numbered) {
      flushParagraph()
      if (bullets.length > 0) {
        blocks.push({ kind: 'bullets', items: bullets })
        bullets = []
      }
      ordered.push(numbered[1] ?? '')
      continue
    }

    flushLists()
    paragraph.push(line)
  }

  flushAll()
  return blocks
}

// inlinePattern matches the emphasis we support. Order matters: bold before
// italic so **text** is not read as two italics.
const inlinePattern = /(`[^`]+`|\*\*[^*]+\*\*|__[^_]+__|\*[^*\n]+\*|_[^_\n]+_)/

// renderInline turns one line into React nodes.
export function renderInline(text: string, keyPrefix = 'i'): ReactNode[] {
  const parts = text.split(inlinePattern).filter((part) => part !== '')
  return parts.map((part, index) => {
    const key = `${keyPrefix}-${index}`
    if (part.length > 2 && part.startsWith('`') && part.endsWith('`')) {
      return (
        <code
          key={key}
          className="rounded bg-raised px-1 py-0.5 font-mono text-[0.9em] text-ink"
        >
          {part.slice(1, -1)}
        </code>
      )
    }
    if (part.length > 4 && part.startsWith('**') && part.endsWith('**')) {
      return (
        <strong key={key} className="font-semibold text-ink">
          {part.slice(2, -2)}
        </strong>
      )
    }
    if (part.length > 4 && part.startsWith('__') && part.endsWith('__')) {
      return (
        <strong key={key} className="font-semibold text-ink">
          {part.slice(2, -2)}
        </strong>
      )
    }
    if (part.length > 2 && part.startsWith('*') && part.endsWith('*')) {
      return (
        <em key={key} className="italic">
          {part.slice(1, -1)}
        </em>
      )
    }
    if (part.length > 2 && part.startsWith('_') && part.endsWith('_')) {
      return (
        <em key={key} className="italic">
          {part.slice(1, -1)}
        </em>
      )
    }
    return <span key={key}>{part}</span>
  })
}

const headingClasses: Record<number, string> = {
  1: 'text-base font-semibold text-ink',
  2: 'text-sm font-semibold text-ink',
  3: 'text-sm font-medium text-ink',
}

export function Markdown({ text }: { text: string }) {
  const blocks = parseBlocks(text)

  return (
    <div className="flex flex-col gap-2 text-sm leading-relaxed text-ink">
      {blocks.map((block, index) => {
        const key = `b-${index}`
        switch (block.kind) {
          case 'heading':
            return (
              <p key={key} className={`mt-1 ${headingClasses[block.level] ?? headingClasses[3]}`}>
                {renderInline(block.text, key)}
              </p>
            )
          case 'bullets':
            return (
              <ul key={key} className="ml-4 flex list-disc flex-col gap-1">
                {block.items.map((item, itemIndex) => (
                  <li key={`${key}-${itemIndex}`} className="pl-0.5">
                    {renderInline(item, `${key}-${itemIndex}`)}
                  </li>
                ))}
              </ul>
            )
          case 'ordered':
            return (
              <ol key={key} className="ml-4 flex list-decimal flex-col gap-1">
                {block.items.map((item, itemIndex) => (
                  <li key={`${key}-${itemIndex}`} className="pl-0.5">
                    {renderInline(item, `${key}-${itemIndex}`)}
                  </li>
                ))}
              </ol>
            )
          case 'code':
            return (
              <pre
                key={key}
                className="overflow-x-auto rounded-[var(--radius-data)] border border-line bg-canvas p-3 text-xs"
              >
                <code className="font-mono text-ink">{block.text}</code>
              </pre>
            )
          case 'rule':
            return <hr key={key} className="border-line" />
          default:
            return (
              <p key={key} className="whitespace-pre-line">
                {renderInline(block.text, key)}
              </p>
            )
        }
      })}
    </div>
  )
}
