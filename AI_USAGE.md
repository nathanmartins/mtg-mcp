# AI Usage Policy

You may use AI tools (LLMs, coding agents, autocomplete) to help write code, tests, and docs for this project.

## You are the author

- Every contribution is attributed to the person who submits it, not to any tool.
- You are responsible for all of it: read it, understand it, test it, and be ready to explain it in review.
- Do not submit code you could not have reviewed yourself.

## No AI attribution or references

Keep AI out of everything that lands in the repository or on GitHub:

- No `Co-authored-by` trailers for an AI tool or its bot account.
- No "Generated with …" footers or similar lines.
- No mention of the tool, model, or prompts in commit messages, PR titles, or PR descriptions.
- No mention in code, comments, tests, or docs.
- No tool-named branches (such as `claude/…` or `copilot/…`).
- No personal agent config, prompt, or session files (such as `CLAUDE.md`, `.claude/`, `.cursor/`).

The repository keeps one tool-neutral [AGENTS.md](AGENTS.md) with guidance for coding agents.
The maintainers own it; change it only in a PR about agent guidance.

Most AI tools add attribution by default; turn it off in your tool's settings.
If it slips into a commit, rewrite your branch before opening the PR.
Maintainers will remove any that remain when merging.

This applies to authorship only.
Docs that explain how to connect an MCP client, such as Claude Desktop, are fine.
