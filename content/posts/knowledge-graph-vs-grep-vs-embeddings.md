---
title: Knowledge Graph vs Grep vs Embeddings for Code Search
date: 2026-12-23
summary: I tested grep, a code knowledge graph and embeddings on the same Go codebase. Each one is good in its own way.
image: /static/posts/knowledge-graph-vs-grep-vs-embeddings.webp
---

AI coding agents spend a lot of their time looking for code. There are three common ways to help them do it: search the text with grep, search by meaning with embeddings, or build a knowledge graph of the code and follow its links.

The comparisons I found usually leave one out. One [2026 paper](https://arxiv.org/html/2603.27277) tests a graph against an agent that uses grep, and lists embeddings as future work. [Another](https://arxiv.org/html/2601.08773) tests graphs against embeddings, but not grep. So I ran all three on the same code.

## The short answer

- **You know the name or the exact text:** use grep.
- **You can only describe what the code does:** use embeddings.
- **You want to follow relationships:** use a graph, but check that it resolves types first.

## The setup

I used [Caddy](https://github.com/caddyserver/caddy) v2.10.0, a web server written in Go. Leaving out tests, that gave me 1,812 functions to search.

- **Grep:** ripgrep
- **Graph:** graphify 0.9.123, using only its syntax-based extraction, with no AI model involved
- **Embeddings:** `bge-small-en-v1.5`, a small general-purpose model, with one vector per function

No AI agent was involved. I measured only whether each method found the right functions.

## Test 1: who calls this function?

I took all 95 functions that have between 4 and 30 callers and used Go's own type checker to get the correct answers. Recall is how many of the real callers were found. Precision is how many of the results were right.

| Method     | Recall | Precision |
| ---------- | ------ | --------- |
| Grep       | 100%   | 82%       |
| Graph      | 53%    | 71%       |
| Embeddings | 17%    | 17%       |

This should be the graph's best test, but it missed about half of the callers. Of the 383 links it missed, 319 crossed from one package to another.

The reason is types. When code says `d.Reset()`, the syntax alone doesn't tell you what `d` is, so you can't be sure which `Reset` it calls. A graph built with type information can answer that. One built only from syntax has to guess or leave the link out.

Grep has the opposite problem. Searching for `Reset(` finds every call, including calls to unrelated functions with the same name. For the 24 functions that shared a name with another one, grep's precision fell to 40%. For unique names it was 96%.

## Test 2: where does this message come from?

Next I picked 50 random strings from the code, such as error messages, and looked for the function containing each one.

- **Grep** found 49.
- **Embeddings** ranked the right function first for 10, and in the top 10 for 27.
- **The graph** found none, because it doesn't store that text.

If you have an exact error message, search for it. Nothing else comes close.

## Test 3: where is the code that does this?

Finally, I wrote 20 questions in plain English, such as "where do we prevent path traversal when joining a url to a folder", and picked the function that answers each one before running anything.

| Method     | Right function in the top 10 |
| ---------- | ---------------------------- |
| Embeddings | 13 of 20                     |
| Graph      | 5 of 20                      |
| Grep       | 4 of 20                      |

For grep, I searched for the words in the question and ranked functions by how many they matched, giving rare words more weight. A person or an AI agent would try better keywords after a bad first result, so grep would do better in real use.

Embeddings matched "path traversal" to `SanitizedPathJoin` on the first try. They also failed badly at times: the function that stops config files from importing each other in a loop came in at number 462.

## What each one costs

Grep needs no setup and is never out of date. The graph took about 5 seconds to build. The embeddings took about 6 minutes on my laptop's CPU. Both of those have to be updated when the code changes.

## What I would use

Start with grep. It's free, and it was the most reliable whenever there was a name or a string to search for. Add embeddings if people often ask questions without knowing the names in the code, especially in a large or unfamiliar project.

Before relying on a graph for "what breaks if I change this?", pick a few functions, compare its answers with your editor's "find references", and see what's missing.

## What this doesn't prove

This is one Go project, one graph tool and one small embedding model. A graph with type information should do much better on the first test, and a model trained on code might do better on the third. Twenty questions is also a small sample, and I wrote them myself.

The paper that compared a graph with a grep-based agent also found a trade-off: the graph used about ten times fewer tokens, but scored 83% on answer quality against the agent's 92%. Its authors suggest using both, and my results point the same way.
