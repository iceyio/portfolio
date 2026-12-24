---
title: Trying Blood, the New Programming Language Faster Than Rust
date: 2026-12-24
summary: Blood promises memory safety without lifetimes and tests without mocks. I tried it on my laptop to see how well that works.
image: /static/posts/blood-programming-language.webp
---

[Blood](https://github.com/anomalyco/blood) is a new systems programming language from Anomaly, the company behind the coding agent [OpenCode](https://github.com/anomalyco/opencode). It compiles to native code and WebAssembly, has no garbage collector, and its compiler is written in Blood.

It was announced in mid-December with a website and some command-line tools, but no compiler. [Hacker News](https://news.ycombinator.com/item?id=50883381) was not impressed. The compiler and source arrived on December 22, so I installed version 0.0.20 on my Linux laptop and tried it.

## Functions say what they touch

This is my favorite part. A function that reads a file has to say so, using `needs`:

```rust
fn page_size() -> u64 needs { std.sys.Fs } {
    let text = std.sys.Fs.read_text("page_size.txt") ?? ""
    std.num.parse_u64(text.trim()) ?? 25
}
```

I left `needs` off a similar function, and the compiler rejected it and told me what to add. You can tell from the first line whether a function uses the disk, the network or the clock.

It also makes testing easier. A test can swap the real file system for one in memory, with no mocking library:

```rust
test "read the page size from a file" {
    provide { std.sys.MemFs } {
        std.sys.write_text("page_size.txt", "50\n")?
        assert page_size() == 50
    }
}
```

## Tests can look for their own bugs

Property tests are built in. You describe something that should always be true, and Blood tries random inputs. This example from the README has a bug:

```rust
fn page_count(rows: u64) -> u64 { rows / 25 }

test "all rows fit on the pages" (seed: u64, mut random: std.Tape) {
    let rows = random.pick(1000)
    assert page_count(rows) * 25 >= rows
}
```

It failed with 535 rows, because the last, partly full page isn't counted. Blood then shrank the input to 1 row, the smallest one that still fails. After I changed the function to `(rows + 24) / 25`, it passed.

## Borrowing without lifetimes

In Rust, a function that returns one of two borrowed strings needs lifetime annotations such as `<'a>`. In Blood, the compiler works that out:

```rust
fn longer(x: str, y: str) -> view str {
    if x.len() >= y.len() { x } else { y }
}

test "view outlives owner" {
    let name = "orbit"
    let best = longer(name, "sun")
    let _ = move name
    assert best.len() == 5
}
```

Here `best` borrows from `name`, so giving `name` away while `best` is still in use should be an error. It is:

```text
cannot mutate or move `name` while view `best` borrows it
```

The message also pointed to the line where the borrow started and suggested using `.clone()`.

This check isn't finished, though. Blood's [security policy](https://github.com/anomalyco/blood/blob/dev/.github/SECURITY.md) says it "still accepts some unsafe programs". Version 0.0.20 came out a day after the first public release and [fixed several memory-safety bugs](https://github.com/anomalyco/blood/releases/tag/v0.0.20) in it. For now, memory safety is a goal and not a guarantee.

## Is it really that fast?

The website says `bgrep`, a search tool written in Blood, is 2.37 times faster than ripgrep at a regex search through a 50 MB log. I tested that against ripgrep 16.0.0, using a log in the same format, and added two searches of my own. These are median times over 30 runs:

| Search                            | bgrep, built from source | bgrep, downloaded | ripgrep |
| --------------------------------- | ------------------------ | ----------------- | ------- |
| The website's regex, one thread   | 37 ms                    | 116 ms            | 66 ms   |
| My own regex and log, one thread  | 30 ms                    | 36 ms             | 37 ms   |
| Counting a word in Blood's source | 27 ms                    | 32 ms             | 54 ms   |

Built from the 0.0.20 source, bgrep won all three, by 1.3 to 2 times. That's impressive against a tool as well tuned as ripgrep.

The version you can download is from December 16, and it was slower than ripgrep on the website's own example. The project's [results file](https://github.com/anomalyco/blood-benchmarks/blob/main/results/v0.0.17/cli-suite.json) says that regex was added to the benchmarks along with a change to how bgrep handles patterns like it. My download seems to be missing that change.

I had other programs open during the test, so treat small differences as noise. A fast search tool also doesn't prove that everything written in Blood will be fast.

The project is open about where it loses. In its [own benchmarks](https://github.com/anomalyco/blood-benchmarks#honest-losses--trade-offs) on a generated project of about a million lines, checking a small edit took 0.08 seconds, against 0.54 for Rust's Cargo. Building after that edit took 9.5 seconds, against 0.74.

## What to be careful about

- **It is huge and very new.** I counted about 3.9 million lines of Blood in the repository. Its public history has 1,180 commits from December 22 and 23 alone. Very few people outside the team can have reviewed much of it.
- **The cryptography is unaudited.** That includes TLS, and the README says not to use either in production.
- **You can't send code.** Bug reports are welcome, but outside pull requests aren't accepted.
- **It is built with coding agents in mind.** The repository includes instructions for them, and the README has a setup prompt to paste into one. It doesn't say how much of Blood was written by AI, though several Hacker News commenters assumed a lot of it was.

## Should you try it?

If you like programming languages, yes. Setup was quick, and every README example I ran did what it said. On Linux x86-64 you need Clang 16 or newer and a fairly recent processor:

```sh
curl -fsSLO https://github.com/anomalyco/blood/raw/HEAD/tools/install/install.sh &&
  sh install.sh
export PATH="$HOME/.blood/bin:$PATH"

blood new hello && cd hello
blood test
```

I wouldn't build anything important with it yet. I'll look again when the ownership checker has had more time, because I'd like `needs` and `provide` in the languages I already use.
