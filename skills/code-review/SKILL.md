---
name: code-review
description: Perform automated code reviews with best practices, security checks, and refactoring suggestions. Use when reviewing code, checking for vulnerabilities, or analyzing code quality.
allowed-tools: Read, Grep, Glob, Bash
---

# Code Review Skill

Perform comprehensive code reviews following industry best practices.

## 0. Scope and Intent (do this first)

When the review targets a change set (`git diff HEAD`, a commit, a branch or a PR):

- Tag each changed hunk `logic` or `non-logic`. `logic` can change runtime behaviour (control flow, state, data shape, ordering, defaults, error handling, side effects, validation, permissions). `non-logic` is naming, formatting, comments, docs or a pure move. When unsure, tag `logic`.
- State the intent of each logic change in one sentence: what the code now does and why the author likely wants it.
- Judge each change against that intent, never against the code it replaced. A difference from the old code is not a defect.

A finding is a **reversal** when its suggested fix would undo a logic change in the diff: restore removed or replaced logic, or invert a condition, default, branch order or comparison the change made. Tag it even when the fix is for a real bug. A reversal needs a concrete case: with input X the result is B, and the intent is A. Without that case, drop the finding.

Mark each finding by what its recommended fix does. A finding whose suggested fix changes runtime behaviour without undoing a change in the diff gets `(changes-logic)` instead. A fix that changes no behaviour (a test, comment, rename or pure refactor) gets neither marker. Never both.

Every finding marked `(reversal)` or `(changes-logic)` also lists the logic its fix changes: one `+ Adds: …` line per behaviour the fix adds and one `- Removes: …` line per behaviour it removes, in plain words. Replaced logic gets both lines. Unmarked findings have no such list.

A whole-repo audit has no change set, so it reports no reversals and says so.

## 1. Security Review

Check for OWASP Top 10 vulnerabilities:

**SQL Injection:**
```bash
# Search for SQL injection risks
grep -r "execute.*\+" . --include="*.py" --include="*.js" --include="*.php"
grep -r "query.*\+" . --include="*.py" --include="*.js"
grep -r "SELECT.*%" . --include="*.py"
```

**XSS (Cross-Site Scripting):**
```bash
# Check for unescaped output
grep -r "innerHTML\s*=" . --include="*.js" --include="*.jsx"
grep -r "dangerouslySetInnerHTML" . --include="*.jsx" --include="*.tsx"
grep -r "render_template_string" . --include="*.py"
```

**Command Injection:**
```bash
# Check for command injection
grep -r "exec\|eval\|system\|shell_exec" . --include="*.py" --include="*.js" --include="*.php"
grep -r "os\.system\|subprocess\.call" . --include="*.py"
grep -r "child_process\.exec" . --include="*.js"
```

**Hardcoded Secrets:**
```bash
# Find potential secrets
grep -r "password\s*=\s*['\"]" . --include="*.py" --include="*.js" --include="*.java"
grep -r "api_key\s*=\s*['\"]" . --include="*.py" --include="*.js"
grep -r "secret\s*=\s*['\"]" . --include="*.py" --include="*.js"
grep -r "Bearer\s\+[A-Za-z0-9]" . --include="*.py" --include="*.js"
```

**Insecure Deserialization:**
```bash
# Check for insecure deserialization
grep -r "pickle\.loads\|yaml\.load\|eval\|exec" . --include="*.py"
grep -r "JSON\.parse.*localStorage" . --include="*.js"
grep -r "unserialize" . --include="*.php"
```

## 2. Code Quality Review

**Complexity Analysis:**
```bash
# Find long functions (potential complexity issues)
grep -n "def \|function " . -r --include="*.py" --include="*.js" | while read line; do
    echo "$line"
done

# Find files with too many lines
find . -name "*.py" -o -name "*.js" | xargs wc -l | sort -rn | head -20
```

**Code Smells:**
```bash
# Find duplicate code patterns
# God classes (too many methods)
grep -c "def \|function " **/*.py **/*.js

# Long parameter lists
grep "def.*,.*,.*,.*,.*," . -r --include="*.py"
grep "function.*,.*,.*,.*,.*," . -r --include="*.js"

# Magic numbers
grep -r "\s[0-9]\{3,\}" . --include="*.py" --include="*.js" | grep -v "test"
```

**Naming Conventions:**
```bash
# Check naming conventions
# Python: snake_case for functions
grep "def [A-Z]" . -r --include="*.py"

# JavaScript: camelCase for functions
grep "function [a-z_]" . -r --include="*.js"

# Constants should be UPPER_CASE
grep "const [a-z]" . -r --include="*.js" --include="*.ts"
```

## 3. Best Practices Review

**Error Handling:**
```bash
# Find bare except clauses (Python)
grep -r "except:" . --include="*.py"

# Find empty catch blocks (JavaScript)
grep -A2 "catch\s*(" . -r --include="*.js" | grep -A1 "{\s*}"

# Find TODO/FIXME comments
grep -r "TODO\|FIXME\|HACK\|XXX" . --include="*.py" --include="*.js" --include="*.java"
```

**Resource Management:**
```bash
# Find files opened without 'with' statement (Python)
grep -r "open(" . --include="*.py" | grep -v "with"

# Find potential memory leaks
grep -r "addEventListener" . --include="*.js" | grep -v "removeEventListener"
```

**Documentation:**
```bash
# Find functions without docstrings (Python)
grep -B1 "def " . -r --include="*.py" | grep -v '"""' | grep -v "'''" | grep -v "#"

# Find exported functions without JSDoc (JavaScript)
grep "export function" . -r --include="*.js" | grep -B3 -v "/\*\*"
```

## 4. Performance Review

**N+1 Query Problems:**
```bash
# Find potential N+1 queries
grep -r "for.*in\|forEach" . --include="*.py" --include="*.js" -A5 | grep "query\|find\|get"
```

**Inefficient Algorithms:**
```bash
# Nested loops (potential O(n²))
grep -r "for.*in" . --include="*.py" --include="*.js" -A3 | grep "for.*in"

# Multiple database calls in loops
grep -r "for\|while" . --include="*.py" --include="*.js" -A5 | grep "query\|execute\|find"
```

**Large File Operations:**
```bash
# Check for files read entirely into memory
grep -r "read()\|readlines()\|readFile" . --include="*.py" --include="*.js"
```

## 5. Dependency Review

**Outdated Dependencies:**
```bash
# Check for outdated npm packages
npm outdated

# Check for Python package updates
pip list --outdated

# Security vulnerabilities
npm audit
pip-audit
```

**Unused Imports:**
```bash
# Python unused imports
grep -r "^import\|^from" . --include="*.py" | cut -d: -f2 | sort | uniq

# JavaScript unused imports
grep -r "^import" . --include="*.js" --include="*.jsx" | cut -d: -f2 | sort | uniq
```

## 6. Testing Coverage

**Missing Tests:**
```bash
# Find source files without corresponding test files
for file in src/**/*.py; do
    testfile="tests/test_$(basename $file)"
    [ ! -f "$testfile" ] && echo "Missing test: $testfile for $file"
done

# Find functions without tests
grep "def test_" tests/ -r | cut -d: -f2 | sort
```

**Test Quality:**
```bash
# Find tests without assertions
grep -r "def test_" . --include="test_*.py" -A10 | grep -v "assert"

# Find disabled tests
grep -r "@skip\|@unittest.skip\|test.skip" . --include="*.py" --include="*.js"
```

## 7. Code Review Checklist

When reviewing code, check:

**Functionality:**
- Does the code do what it's supposed to do?
- Are edge cases handled?
- Is error handling appropriate?

**Security:**
- No SQL injection vulnerabilities
- No XSS vulnerabilities
- No hardcoded secrets
- Input validation present
- Output encoding applied

**Performance:**
- No N+1 query problems
- Efficient algorithms used
- Proper indexing on database queries
- No unnecessary loops or operations

**Maintainability:**
- Code is readable and well-organized
- Proper naming conventions
- Adequate comments and documentation
- Functions are small and focused
- DRY principle followed

**Testing:**
- Unit tests present
- Tests cover edge cases
- Tests are maintainable
- Good test coverage

**Dependencies:**
- No unnecessary dependencies
- Dependencies are up to date
- No known vulnerabilities

## 8. Automated Code Review Tools

**Python:**
```bash
# Linting
pylint src/
flake8 src/
black --check src/

# Security
bandit -r src/
safety check

# Complexity
radon cc src/ -a
radon mi src/
```

**JavaScript:**
```bash
# Linting
eslint .
prettier --check .

# Security
npm audit
snyk test

# Complexity
npx complexity-report src/
```

**Type Checking:**
```bash
# Python
mypy src/

# TypeScript
npx tsc --noEmit

# JavaScript (with JSDoc)
npx typescript --allowJs --checkJs --noEmit src/**/*.js
```

## 9. Review Report Format

Provide feedback in this structure:

```markdown
# Code Review Report

## Summary
- Files reviewed: X
- Critical issues: X
- Warnings: X
- Suggestions: X
- Changes-logic: J of M findings.
- Reversal-related: K of M findings.
- Logic-related: N of M findings.

## Critical Issues
1. [File:Line] [logic] (changes-logic) Security: SQL Injection risk in user input
   + Adds: query values are passed as parameters
   - Removes: query text built from user input
2. [File:Line] [logic] (changes-logic) (pre-existing) Security: Hardcoded API key
   + Adds: the key is read from the environment
   - Removes: the key written in the source

## Warnings
3. [File:Line] [logic] (changes-logic) Performance: N+1 query in loop
   + Adds: one batched query for all rows
   - Removes: one query per row

## Suggestions
4. [File:Line] [non-logic] Rename variable to match surrounding code

## Reversals (the fix would undo a change in this diff)
5. [File:Line] [logic] (reversal) Warning: new default skips validation; empty input is saved, intent was to reject it
   + Adds: empty input is rejected again
   - Removes: saving empty input by default

## Positive Observations
- Good test coverage
- Well-documented functions
- Proper error handling

## Logic Changes
- Changed: empty input is now accepted by default
```

Tag rules:
- Every finding carries exactly one `[logic]` or `[non-logic]` tag, based on the hunk it is about, not its severity.
- `(pre-existing)` marks a problem the diff did not introduce.
- `(changes-logic)` follows the tag on findings whose fix changes behaviour without undoing a change. It does not move the finding.
- `(reversal)` goes only on `[logic]` findings. List them all in the Reversals section, after every other finding, each with its severity, and continue the numbering.
- Within each severity, list `[logic]` findings first.
- `Logic Changes` is the last section: one `Added` or `Changed` bullet per behaviour the diff changes, in plain words, with no paths, line numbers, symbols or code. If none, write `No logic changes.`
- For a whole-repo audit, omit `(pre-existing)`, write `Reversal-related: not applicable (no change set).` and omit `Logic Changes`.

## 10. Common Review Patterns

**Python Specific:**
```bash
# Check for mutable default arguments
grep "def.*=\[\]" . -r --include="*.py"
grep "def.*={}" . -r --include="*.py"

# Check for string concatenation in loops
grep -A5 "for.*in" . -r --include="*.py" | grep "+="
```

**JavaScript Specific:**
```bash
# Check for var instead of let/const
grep "\svar\s" . -r --include="*.js"

# Check for == instead of ===
grep "==\|!=" . -r --include="*.js" | grep -v "===" | grep -v "!=="

# Check for missing 'use strict'
head -5 src/**/*.js | grep -L "use strict"
```

## When to Use This Skill

Use `/code-review` when:
- Reviewing pull requests
- Conducting security audits
- Checking code quality before deployment
- Onboarding new code into a project
- Performing pre-commit reviews
- Analyzing legacy code
- Preparing for code refactoring

The skill will analyze code and provide actionable feedback on security, quality, performance, and best practices.
