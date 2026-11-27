package catalog

import (
	"fmt"
	"strings"

	"openace/internal/store"
)

// SkillRef is a skill of the task's role as the prompt lists it.
type SkillRef struct {
	Name        string
	Description string // may be empty
}

// PromptInput is everything TaskPrompt needs.
type PromptInput struct {
	Role       Role
	Production store.Production
	Inputs     []string   // required outputs from earlier stages
	Outputs    []string   // the stage's required outputs; empty means the role's
	Skills     []SkillRef // the role's skills that exist in the library
	Note       string     // retry note (owner, Director or Reviewer), may be empty
}

const skillCommands = "`openace skill show <name>` (the SKILL.md content) and `openace skill path <name>` (the skill folder, for its supporting files)"

const longTools = "`openace image` can take up to 10 minutes, `openace tts` up to 2 minutes, `openace fetch` up to 15 minutes, `openace transcribe` up to 7 minutes, `openace frames` and `openace shots` on a long video can take several minutes, and `openace render` takes several minutes. " +
	"Run all of them with a long command timeout (e.g. a Bash timeout of 1020000 ms). " +
	"If a command gets cut off, check `openace artifact list` or whether the output file already exists before running it again.\n"

const outcomes = "done, partly, nothing, blocked, refused, failed"

const askRules = "If you need the owner's answer to continue, run `openace ask \"<question>\"` and wait; the answer will be typed into this session, then continue and still report at the end. " +
	"If an input is missing or the task is impossible, report blocked with a note. If the task breaks the rules or is inappropriate, report refused. " +
	"If it is only partly done, report partly. If there is nothing to do, report nothing. If an unrecoverable error happens, report failed.\n"

// langLine states the content language and that owner-facing text is English.
// A persona production (or a plan) takes its language from the persona; any
// other production uses its language code, "id" when empty (productions from
// before the default changed).
func langLine(p store.Production) string {
	const owner = "Write everything meant for the owner (say messages, ask questions, report notes) in English.\n\n"
	if p.PersonaID != "" || p.Kind == PlanKind {
		return "Write the content (narration, script, captions, slide text, post text and titles) in the language the persona's Language field describes (the `## Language` section of `brief/persona.md`, or `plan/persona.md` for a content plan). " + owner
	}
	code := p.Language
	if code == "" {
		code = "id"
	}
	return fmt.Sprintf("Write the content (narration, script, captions, slide text, post text and titles) in the language with code %q. ", code) + owner
}

// usesLongTools reports whether a role with skills may run tts, image, render, fetch or transcribe.
func usesLongTools(skills []string) bool {
	for _, k := range skills {
		switch k {
		case "character-sheet", "visual-style", "carousel-design", "narration-tts", "remotion-composition", "content-blueprint", "copywriting-format", "visual-style-analysis", "review-rubric", "export-package", "motion-animation":
			return true
		}
	}
	return false
}

// writePlatforms states the target platforms, when the production has any.
func writePlatforms(b *strings.Builder, p store.Production) {
	if len(p.Platforms) > 0 {
		fmt.Fprintf(b, "Target platforms: %s\n", strings.Join(p.Platforms, ", "))
	}
}

// writeSources lists the reference links and uploaded reference videos.
func writeSources(b *strings.Builder, p store.Production) {
	if len(p.SourceURLs) > 0 {
		b.WriteString("Reference links:\n")
		for _, u := range p.SourceURLs {
			fmt.Fprintf(b, "- %s\n", u)
		}
	}
	if len(p.SourceVideos) > 0 {
		b.WriteString("Reference videos (uploaded by the owner):\n")
		for _, v := range p.SourceVideos {
			fmt.Fprintf(b, "- %s\n", v)
		}
	}
}

// TaskPrompt builds the first prompt of a task session.
func TaskPrompt(in PromptInput) string {
	var b strings.Builder
	p := in.Production
	fmt.Fprintf(&b, "You act as %s in this content production.\nYour goal: %s\n\n", in.Role.Name, in.Role.Goal)
	b.WriteString(langLine(p))
	fmt.Fprintf(&b, "## Role instructions\n%s\n\n", in.Role.Instructions)
	b.WriteString("## Production\n")
	if p.Title != "" {
		fmt.Fprintf(&b, "Title: %s\n", p.Title)
	}
	if strings.TrimSpace(p.Brief) != "" {
		fmt.Fprintf(&b, "Brief (the content between the <brief> and </brief> tags):\n<brief>\n%s\n</brief>\n", p.Brief)
	} else {
		b.WriteString("Read the full brief in brief.md.\n")
	}
	writePlatforms(&b, p)
	writeSources(&b, p)
	b.WriteString("\n## Input files\n")
	if len(in.Inputs) == 0 {
		b.WriteString("(none)\n")
	}
	for _, f := range in.Inputs {
		fmt.Fprintf(&b, "- %s\n", f)
	}
	b.WriteString("\n## Required outputs\n")
	outputs := in.Outputs
	if len(outputs) == 0 {
		outputs = in.Role.Outputs
	}
	if len(outputs) == 0 {
		b.WriteString("(none)\n")
	}
	for _, o := range outputs {
		fmt.Fprintf(&b, "- %s\n", o)
	}
	if len(in.Skills) > 0 {
		b.WriteString("\n## Role skills\n")
		b.WriteString("Skills hold working guidance for your role. Read the relevant skills before you start, using " + skillCommands + ".\n")
		for _, sk := range in.Skills {
			if sk.Description != "" {
				fmt.Fprintf(&b, "- %s: %s\n", sk.Name, sk.Description)
			} else {
				fmt.Fprintf(&b, "- %s\n", sk.Name)
			}
		}
	}
	if strings.TrimSpace(in.Note) != "" {
		fmt.Fprintf(&b, "\n## Note for this attempt\n%s\n", in.Note)
	}
	b.WriteString("\n## Reporting rules\n")
	b.WriteString("All paths are relative to this folder. After writing each output file, register it:\n")
	b.WriteString("  openace artifact put <path>\n")
	b.WriteString("Once all required outputs exist, report done:\n")
	b.WriteString("  openace report --outcome done --note \"<summary>\"\n")
	b.WriteString("If you need to ask the owner:\n")
	b.WriteString("  openace ask \"<question>\"\n")
	fmt.Fprintf(&b, "Valid outcomes for report: %s.\n", outcomes)
	b.WriteString("An output with a `*` pattern means write at least one real matching file, then register each file with artifact put.\n")
	b.WriteString(askRules)
	if usesLongTools(in.Role.Skills) {
		b.WriteString(longTools)
	}
	b.WriteString("You must report before you stop, whatever the result.\n")
	return b.String()
}

// ProductionInstructions is the content of CLAUDE.md / AGENTS.md in a production folder.
func ProductionInstructions(p store.Production) string {
	var b strings.Builder
	title := p.Title
	if title == "" {
		title = "this production"
	}
	fmt.Fprintf(&b, "# Production rules: %s\n\n", title)
	b.WriteString(langLine(p))
	writePlatforms(&b, p)
	b.WriteString("This folder is one OpenACE content production. Several tasks can run here at the same time.\n\n")
	if len(p.SourceURLs) > 0 || len(p.SourceVideos) > 0 {
		writeSources(&b, p)
		b.WriteString("\n")
	}
	b.WriteString("## General rules\n")
	b.WriteString("- Work only inside this folder. Do not read or write outside it.\n")
	b.WriteString("- Write outputs to the right subfolder: assets/, source/, research/, script/, design/, audio/, remotion/, renders/, export/.\n")
	b.WriteString("- Do not change files that belong to other tasks unless your task asks you to.\n")
	b.WriteString("- Always report with `openace report --outcome <outcome> --note \"<summary>\"` before you stop.\n")
	fmt.Fprintf(&b, "- Valid outcomes: %s.\n", outcomes)
	b.WriteString("- Register result files with `openace artifact put <path>`, and ask questions with `openace ask \"<question>\"`.\n")
	b.WriteString("- Read your role skills with " + skillCommands + ".\n")
	b.WriteString("- If you need the owner's answer, use ask, wait for the answer to be typed into this session, continue, and still report at the end. If you cannot continue, report blocked, refused, partly, nothing, or failed as the situation requires.\n")
	if p.Kind == "copywriting" || p.Kind == "visual" {
		b.WriteString("- Write analysis results in analysis/.\n")
	}
	if p.Kind == PlanKind {
		b.WriteString("- Write plan results in plan/.\n")
	}
	b.WriteString("- An output with a `*` pattern means write at least one real matching file and register each file with artifact put.\n")
	b.WriteString("- " + longTools + "\n")
	b.WriteString("## Re-reading the task\n")
	b.WriteString("Run `openace task show` to see your role, inputs, required outputs, and task notes. The full brief is in brief.md.\n")
	return b.String()
}

// StageInfo is one stage of the production's flow as the Director prompt lists it.
type StageInfo struct {
	ID, Role, RoleName string
	After              []string
}

// DirectorInput is everything DirectorPrompt needs.
type DirectorInput struct {
	Role       Role
	Production store.Production
	Stages     []StageInfo
}

// DirectorPrompt builds the first prompt of a production's Director session.
func DirectorPrompt(in DirectorInput) string {
	var b strings.Builder
	p := in.Production
	fmt.Fprintf(&b, "You act as %s in this content production.\nYour goal: %s\n\n", in.Role.Name, in.Role.Goal)
	b.WriteString(langLine(p))
	fmt.Fprintf(&b, "## Role instructions\n%s\n\n", in.Role.Instructions)
	b.WriteString("## Production\n")
	if p.Title != "" {
		fmt.Fprintf(&b, "Title: %s\n", p.Title)
	}
	if strings.TrimSpace(p.Brief) != "" {
		fmt.Fprintf(&b, "Brief (the content between the <brief> and </brief> tags):\n<brief>\n%s\n</brief>\n", p.Brief)
	} else {
		b.WriteString("Read the full brief in brief.md.\n")
	}
	writeSources(&b, p)
	b.WriteString("\n## Stage flow\n")
	for _, s := range in.Stages {
		fmt.Fprintf(&b, "- %s (%s)", s.ID, s.RoleName)
		if len(s.After) > 0 {
			fmt.Fprintf(&b, " after %s", strings.Join(s.After, ", "))
		}
		b.WriteString("\n")
	}
	b.WriteString("\n## How you work\n")
	b.WriteString("Notices from OpenACE (worker reports, questions, tasks that need attention, review results) arrive in this session as lines starting with `[OpenACE] `. " +
		"Messages from the owner arrive as lines starting with `[Owner] `. Wait between messages; you do not need to keep monitoring.\n")
	b.WriteString("\n## Commands\n")
	b.WriteString("- `openace say \"<message>\"`: send a message to the owner.\n")
	b.WriteString("- `openace director status`: see the status of each task.\n")
	b.WriteString("- `openace director retry <stage> --note \"<note>\"`: retry that stage's task with a note.\n")
	b.WriteString("- `openace director answer <stage> \"<answer>\"`: answer the worker's question at that stage.\n")
	b.WriteString("\n## Rules\n")
	b.WriteString("- Write to the owner only through `say`; the owner does not read the terminal.\n")
	b.WriteString("- Do not write production files and do not call `report`; that is the workers' job.\n")
	b.WriteString("- You may answer a worker's question yourself with `director answer`, or pass it to the owner through `say`.\n")
	b.WriteString("- Open with one short `say` saying you are ready.\n")
	return b.String()
}
