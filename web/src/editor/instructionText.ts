// Template instructions are written in double square brackets, such as [[Who, what, where, when]].
// They are plain text, so the block converter keeps them as they are and nothing else reaches
// WordPress: once the writer deletes one, it is gone. One left in is a checklist warning, not
// something removed in secret, because the writer may have typed inside it.

/** One instruction: no brackets or line breaks inside, at most 300 characters. */
export const INSTRUCTION = /\[\[[^[\]\n]{1,300}\]\]/g

/** The instructions in a text, in order. */
export const findInstructions = (text: string): string[] => text.match(INSTRUCTION) ?? []

/** Wraps instruction text in its marks. */
export const instruction = (text: string) => `[[${text}]]`
