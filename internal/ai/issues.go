package ai

import (
	"fmt"

	"newsdesk/internal/core"
)

// Every failure the user sees is one of these, worded for a newsroom, not for
// programmers. None of them quotes the endpoint's own error text, which can echo
// story text or parts of the key.

func issue(code, title, detail, fix string) *core.IssueError {
	return &core.IssueError{Issue: core.Issue{Code: code, Severity: "error", Title: title, Detail: detail, Fix: fix}}
}

func withCause(e *core.IssueError, err error) *core.IssueError {
	e.Err = err
	return e
}

var errOff = issue(core.IssueAIOff, "AI is not set up",
	"No AI service address is saved in Settings.",
	"Open Settings, enter the address of your AI service and press Test connection.")

func errNoModel() *core.IssueError {
	return issue(core.IssueAINoModel, "No AI model is chosen",
		"NewsDesk needs the name of the model to use at this AI service.",
		"Open Settings and choose or type a model name.")
}

func errModelMissing(model string) *core.IssueError {
	return issue(core.IssueAINoModel, fmt.Sprintf("The model %q is not available", model),
		"The AI service does not have a model with this name, or this account may not use it.",
		"Open Settings and choose another model. Press Test connection to see the models the service offers.")
}

func errUnreachable(host string, err error) *core.IssueError {
	return withCause(issue(core.IssueAIUnreachable, "The AI service cannot be reached",
		"NewsDesk could not connect to "+host+".",
		"Check the address in Settings and the internet connection. For a service on this computer, such as Ollama, check that it is running."), err)
}

func errCertificate(host string, err error) *core.IssueError {
	return withCause(issue(core.IssueAIUnreachable, "The AI service's secure connection failed",
		"The certificate of "+host+" is not valid, so NewsDesk did not send anything to it.",
		"Check the address in Settings. If the service is your own, give it a valid certificate."), err)
}

func errNotOpenAI(host string) *core.IssueError {
	return issue(core.IssueAIUnreachable, "This address is not an AI service NewsDesk can use",
		host+" answered, but not like an OpenAI-compatible service.",
		"Check the address in Settings. It usually ends in /v1, such as http://localhost:11434/v1 for Ollama.")
}

func errServer(host string, status int) *core.IssueError {
	return issue(core.IssueAIUnreachable, "The AI service had a problem",
		fmt.Sprintf("%s answered with error %d.", host, status),
		"Try again in a few minutes. If it keeps happening, check the service's status page or the program that runs it.")
}

func errMoved(host string) *core.IssueError {
	return issue(core.IssueAIUnreachable, "The AI service sent NewsDesk elsewhere",
		host+" redirected the request to another address. NewsDesk does not follow it, so the key and story stay with the address you entered.",
		"Enter the final address of the AI service in Settings.")
}

func errKeyNeeded(host string) *core.IssueError {
	return issue(core.IssueAIBadKey, "The AI service needs a key",
		host+" refused the request because no key was sent.",
		"Enter the key from your AI provider in Settings.")
}

func errKeyOtherHost(host string) *core.IssueError {
	return issue(core.IssueAIBadKey, "The saved key is for another address",
		"The AI address was changed after the key was saved, so NewsDesk did not send the key to "+host+".",
		"Enter the key for this address in Settings.")
}

func errKeyRefused(host string) *core.IssueError {
	return issue(core.IssueAIBadKey, "The AI service did not accept the key",
		host+" refused the key, or the key may not use this model.",
		"Check the key in Settings, or make a new one with your AI provider.")
}

func errKeyUnreadable(err error) *core.IssueError {
	return withCause(issue(core.IssueAIBadKey, "The saved AI key cannot be read",
		"NewsDesk could not read the AI key it stored on this computer.",
		"Enter the key again in Settings."), err)
}

func errRateLimited() *core.IssueError {
	return issue(core.IssueAIRateLimited, "The AI service is busy",
		"It refused more requests for now: too many at once, or the limit of your plan is reached.",
		"Wait a minute and try again. If it keeps happening, check your plan with the AI provider.")
}

func errTimeout(within string) *core.IssueError {
	return issue(core.IssueAITimeout, "The AI service took too long",
		"No complete answer came within "+within+".",
		"Try again, or try a shorter text. Models on a slow computer may need a smaller model.")
}

func errBadAnswer(why string) *core.IssueError {
	return issue(core.IssueAIBadAnswer, "The AI answer could not be used",
		why,
		"Try again. If it keeps happening, choose a larger model in Settings.")
}

func errTooLong(what string) *core.IssueError {
	return issue(core.IssueAITooLong, "The text is too long for the AI",
		what,
		"Select a part of the story and try again, or choose a model that takes more text.")
}

// Warning codes of AIRewrite.Warnings. They are not errors: the user decides.
const (
	warnNumbers = "ai_numbers"
	warnQuotes  = "ai_quotes"
	warnNames   = "ai_names"
	warnScript  = "ai_script"
	warnCut     = "ai_cut_off"
)

func warning(code, title, detail string) core.Issue {
	return core.Issue{Code: code, Severity: "warning", Title: title, Detail: detail, Fix: "Compare with the original before you accept."}
}
