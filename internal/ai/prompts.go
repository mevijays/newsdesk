package ai

import (
	"fmt"
	"strings"

	"newsdesk/internal/core"
)

// All text sent to the model is in this file, so that it can be read and tuned
// in one place. Small local models follow short, plain rules best. Every answer
// is checked afterwards: the prompts reduce mistakes, they are not trusted.

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

const keepRules = `- Keep the writer's language and script. Never translate. Never change Devanagari letters to Latin letters or Latin letters to Devanagari.
- Do not change names, numbers, dates, quotations (text inside quotation marks) or facts. Add no new facts.`

// languageNote tells the model what it is reading.
func languageNote(lang string) string {
	switch lang {
	case core.LangHindi:
		return "The text is Hindi written in Devanagari script. Answer in Hindi in Devanagari."
	case core.LangHinglish:
		return "The text is Hinglish: Hindi written in Latin letters, mixed with English words. Hinglish words such as hai, nahi, bahut, kya, aur are correct and have no fixed spelling: never mark them as mistakes, never change their spelling and never replace them with English. Write Hinglish in Latin letters."
	default:
		return "The text is English. Indian names and Hindi words in it are correct."
	}
}

const testPrompt = "Reply with the single word OK."

func testMessages() []message {
	return []message{{"user", testPrompt}}
}

// reviewItem is one numbered piece of text in a review request.
type reviewItem struct {
	n    int // number shown to the model
	key  string
	text string
}

func reviewMessages(lang string, items []reviewItem) []message {
	system := `You are a careful copy editor at a news publisher. You find spelling, grammar and clarity mistakes.
Rules:
` + keepRules + `
- ` + languageNote(lang) + `
- Suggest only real mistakes. Leave correct text alone. Keep each change small: one word or a short phrase.
- "find" must be copied exactly from the paragraph, character for character.
Answer with JSON only, no other text. The answer is a list like this:
[{"p": 1, "find": "exact words from paragraph 1", "replace": "corrected words", "kind": "spelling", "reason": "short reason in English", "context": "a few words around find, copied exactly"}]
"kind" is one of spelling, grammar, clarity, style. If there are no mistakes, answer [].`
	var b strings.Builder
	b.WriteString("Check these paragraphs. The number in brackets is \"p\".\n\n")
	for _, it := range items {
		label := ""
		if it.key == "title" {
			label = " (headline)"
		}
		fmt.Fprintf(&b, "[%d]%s %s\n\n", it.n, label, it.text)
	}
	return []message{{"system", system}, {"user", strings.TrimSpace(b.String())}}
}

var modeTasks = map[string]string{
	core.RewriteShorter:   "Make the text about half as long. Keep the most important facts.",
	core.RewriteLonger:    "Make the text a little longer and fuller by explaining what is already there. Do not add any new facts, names or numbers.",
	core.RewriteSimpler:   "Rewrite the text in simpler, shorter sentences with everyday words that any reader understands.",
	core.RewriteFormal:    "Rewrite the text in a formal tone suitable for a serious news report.",
	core.RewriteHeadlines: "Write 5 different headlines for this text. Each headline is under 15 words. Write one headline per line, with no numbers, no bullets, no quotation marks around it and nothing else.",
	core.RewriteSummary:   "Write a summary of the text in 2 or 3 sentences.",
}

func rewriteMessages(mode, lang, text, context string) []message {
	system := `You are an editor at a news publisher. You rewrite text as asked.
Rules:
` + keepRules + `
- ` + languageNote(lang) + `
- Answer with the result only: no introduction, no notes, no explanation, no quotation marks around it.`
	if mode != core.RewriteHeadlines {
		system += "\n- Separate paragraphs with one blank line."
	}
	var b strings.Builder
	b.WriteString(modeTasks[mode])
	if context != "" {
		b.WriteString("\n\nThe rest of the story, for reference only. Do not rewrite it or repeat it:\n<<<\n" + context + "\n>>>")
	}
	b.WriteString("\n\nText:\n<<<\n" + text + "\n>>>")
	return []message{{"system", system}, {"user", b.String()}}
}
