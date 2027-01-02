# The TypeScript target

The TypeScript target (`"typescript"`) lives in `emitters/typescript`. These documents state what
TypeScript decides, and link the shared rules those decisions answer. A measurement names its
compiler or runtime, and one of the golden spec is of spec @5b7e5e40, morphic @dafb5a08. What was
compiled of the golden spec is a throwaway emitter's output in the forms these documents state.

## Values as JSON

TypeScript's types are erased when it compiles, so a value holds only what the program put in it.
**An SDK hands its caller the JSON the API sent, under the names the API uses.** No codec is
generated for any type. The runtime reads a body with `JSON.parse` and changes one thing: an integer
a `number` cannot hold arrives as a `bigint` ([integers](types.md#integers)).

Code runs only where `JSON.parse` gives a wrong value, never where it gives an inconvenient one:

| Value | What `JSON.parse` gives | Code |
|---|---|---|
| an integer a `number` does not hold | another integer: `9007199254740993` reads as `9007199254740992` | read as a `bigint` |
| a number past a double's range, `1e400` or its digits written out | `Infinity`, which `JSON.stringify` writes as `null` | refused |
| a timestamp, a date, a duration | its text, the offset and every digit whole | none |
| bytes | their base64 text | none |
| a numeric tag, `10016.0` | the number 10016, which `===` compares by value | none |
| a map's key | its text | none |
| a member | under its wire name | none |

Two designs lost on what they cost and on what they lose:

- **Codecs for the types that need one**, a `Date` for a timestamp and a `Uint8Array` for bytes. Of
  the golden spec's 4,002 JSON success bodies, 2,009 reach a timestamp, so half the SDK would carry
  codecs. A `Date` also loses what was sent: `2014-03-01T12:21:02.123456+02:00` reads back as
  `2014-03-01T10:21:02.123Z`.
- **Codecs for every type**, which cased member names need. 3,349 of those bodies reach a member
  whose camel-case name is not its wire name.

A caller pays for this in three places: it parses a timestamp, it decodes base64, and it writes
`zone.created_on` for `zone.createdOn`.

Where a shared document says a decoder refuses, drops or substitutes a value, TypeScript hands the
value on: an undeclared member, a `null` for a member that admits none, an unlisted enum value, a
fraction in an `integer`. Its types say what the document promises and check nothing at run time.
Where a shared document says an encoder writes something, the caller's value is written as it is
([unions](unions.md#the-tag)).

## The language floor

**The declarations are read by TypeScript 5.0 or newer, and the output runs on Node.js 22.12 or
newer, Deno, Bun, Cloudflare Workers and browsers.** Measured over a client of the golden spec's
`Accounts` group:

- **The compiler.** A caller's program compiled with 5.0.4, 5.2.2, 5.6.3, 5.7.3, 5.8.3, 5.9.3, 6.0.3
  and 7.1.2, with `strict` on and off, and with `exactOptionalPropertyTypes` and
  `noUncheckedIndexedAccess` on. `export type *`, which the entry file uses, sets the floor at 5.0.
- **The caller's `lib`.** It needs the web's types, from `dom`, `webworker` or `@types/node`, and
  ES2018 or newer. With none of the three the declarations fail (`TS2304`).
- **The runtime.** One program making ten calls gave the same results on Node.js 22.24.0 and
  24.24.0, Bun 1.4.5, Deno 2.9.10, workerd 2026-12-29 and Chromium 159. Firefox and Safari were not
  run.

The JavaScript is ES2022, and the runtime uses `fetch`, `Headers`, `AbortController`,
`ReadableStream` and `crypto.getRandomValues`, from which it also draws an idempotency key. It does
without newer features that would raise the floor for nothing it needs: the reviver's
`context.source` and `JSON.rawJSON` (Safari 18.4, Firefox 135), `AbortSignal.any` (Safari 17.4),
iterating a `ReadableStream` (Safari 27), and `Symbol.asyncDispose`, whose declaration also fails
for a caller whose `lib` lacks `esnext.disposable` (`TS2550`, 7.1.2). The versions are those of
`@mdn/browser-compat-data` 8.1.14.

Node.js 22 is the oldest line still supported, and 22.12.0 the first of it where `require` of an ES
module needs no flag: 22.11.0 refused the package (`ERR_REQUIRE_ESM`).

## Modules

**The package holds ES modules alone.** A second CommonJS build would give one program two copies of
the runtime, and one copy's `Connection` is no other's. What a caller's settings accept, measured:

| The caller's setting | Its own modules | Result |
|---|---|---|
| `module: nodenext` or `node16` | ES | compiles, 5.0.4 to 7.1.2 |
| `moduleResolution: bundler` | ES | compiles, 5.0.4 to 7.1.2 |
| `module: preserve`, `moduleResolution: bundler` | CommonJS | compiles from 5.6.3, the first tried that has it |
| `module: nodenext` | CommonJS | compiles from 5.8.3; before it, `TS1479` |
| `module: node20` | CommonJS | compiles from 5.9.3, the first tried that has it |
| `module: node16` or `node18` | CommonJS | `TS1479` on every version that has it |
| `moduleResolution: node10` | CommonJS | `TS2307` on every entry up to 5.9.3; 6.0.3 and 7.1.2 refuse the setting |

At run time `require` loaded the package on Node.js 20.20.2, 22.24.0 and 24.24.0 and on Bun 1.4.5.
So a CommonJS caller needs 5.8 under `nodenext`, or a bundler's resolution, and changes none of its
code. A loader of its own is another matter: Jest 30.5.2 refused the package from a CommonJS test on
22.24.0 until told to transform it.

## The package

```
package.json, tsconfig.json   written once, then the owner's
src/index.ts                  the root unit's entry
src/units/runtime.ts          the entry of each other unit: runtime, shared, a group
src/internal/…                what generated code alone calls
src/client.ts, src/<group>.ts, src/models.ts
```

`package.json` names its entries by two patterns, so a unit added later changes nothing in it:

```json
"type": "module",
"sideEffects": false,
"exports": { ".": "./dist/index.js", "./*": "./dist/units/*.js" }
```

A dependency a type-table row names is probed by the build check, `npm pkg get
'dependencies[<name>]'`, whose brackets take a name holding a dot, as `decimal.js` does, so one its
owner's file lacks, or holds below the row's `MinVersion`, is reported with the `npm install` that
adds it. The file is written once, stating `0.0.0`, because npm requires a version there and the
version is its owner's ([surface
verification](../../surface-verification.md#the-level-a-regeneration-reports)). The target emits
TypeScript source, and the owner's `build` script compiles it to `dist`. Emitting JavaScript and
declaration files itself was the alternative: it saves a caller nothing and needs a second printer.

## Options

Version 1 of the target's own options, beside [those every target
has](../../contract/options.md#common-sdk-target-options):

| Key | Holds | Default |
|---|---|---|
| `package` | the package's npm name, `@example/sdk` | required |
| `errorStyle` | how a failure reaches its caller ([failures](errors.md#how-a-failure-reaches-its-caller)) | `throw`, the one built |

## Output units

A TypeScript [unit](../../refine/output-units.md) is an entry of the package: the root is
`<package>`, the [runtime's](../../refine/output-units.md#the-runtimes-unit) `<package>/runtime`, a
group's `<package>/<group>`. Units may import each other in a cycle, which ES modules admit.

Files are not units. No caller can name one, so a declaration may move between files and break
nobody. A unit's declarations are divided by the top-level group that alone reaches them, with
`models.ts` for those several groups reach or none does, and under `SplitByGroup` `shared.ts` for
the shared unit's. A partition's files sit in a folder of its own, `src/<unit>/models.ts`, so no
file holds two units' names: in one file, a `Status` of each of two source files was a duplicate
identifier (`TS2300`). One file for each declaration was measured and lost: of the golden spec's
26,432 a compile read 20,669 files, in 3.8 s against 2.3 s (6.0.3).

The default [limit](../../refine/output-units.md#the-size-check) is 30,000 declarations. Callers pay
for a unit's size, since a compile and an editor read the whole of what they import. With the golden
spec's 26,432 declarations in one entry, a caller of one method took, under `skipLibCheck`:

| | 26,432 | 52,864 | 79,296 |
|---|---|---|---|
| `tsc` 6.0.3 | 0.9 s, 0.25 GB | 1.5 s, 0.43 GB | 2.1 s, 0.62 GB |
| `tsc` 7.1.2 | 0.2 s, 0.09 GB | 0.2 s, 0.16 GB | 0.3 s, 0.24 GB |
| an editor's first completion (6.0.3) | 1.1 s | 2.0 s | 2.7 s |
| a completion after an edit | 0.10 s | 0.14 s | 0.17 s |

The larger two hold copies of the first. A caller of one group's own entry took 0.4 s and 0.07 GB.

## What a caller reaches of the runtime

`exports` names no file under `src/internal`, so a caller's import of one fails to compile
(`TS2307`) and to load (`ERR_MODULE_NOT_FOUND`, and `MODULE_NOT_FOUND` from `require`, Node.js
22.24.0). A type a caller names keeps its state in a `#private` field, and `src/internal` reads it
through a function the class's `static` block hands out. The declaration file then shows `#private;`
in its place, and for a class only the runtime builds, a `Connection`'s, a `private constructor()`.
A failure's constructor stays public, since failures extend one another and a caller's may extend
them.

- **What it opens.** A caller builds a group's client itself: `connect(options)` returns a
  `Connection`, which holds the transport, the server and the credentials and shows none of them,
  and `new AccountsClient(connection)` takes it. `Client` is the same with every group as a member.
  The reason is what a program ships: on the golden spec one calling a method through `Client` was
  913,793 bytes, bundled and minified by esbuild 0.28.2, and one importing that group's class alone
  1,408.
- **What `#private` costs.** A class holding such a field is nominal, so a test cannot pass an
  object literal as an `AccountsClient`. `Pick<AccountsClient, "accountsAccountDetails">` drops the
  field and is what a caller's own functions should take ([request
  shaping](../../refine/requests.md)). No client interface is generated beside the class.

## The target AST

`emitters/typescript/tsast` holds [one node per
declaration](../../refine/target-ast.md#one-node-per-declaration-and-a-record-for-each-body): a type
alias; a class, a client's, a receiver's or a receiver's response; a function; and a constant, an
operation's record. An alias holds a type expression, a sum of its own: a named type, a literal, a
union, an intersection, an object with its members and its index signature, a list, a tuple and
`unknown`. An object's member holds its wire name, and no identifier beside it.

No type has a codec, so the kinds of body are few:

| Body | The function it is of | What the record holds |
|---|---|---|
| `SendRequest` | an operation's method | the operation's constant, and the arguments it sends |
| `ReturnPager` | a pager's method | the operation's constant, and the strategy, the first page and the paths of the items, the total and the continuation |
| `BuildClient` | a client's constructor | each group's client |
| `RunChecks` | a `validate` function | each constraint, and the member it bounds |
| `ParseRequest`, `WriteResponse` | a receiver's parse method, a response type's `toResponse` | the operation's constant, and the response's status and headers |

An operation's constant holds the method, the URL template, each binding, the credentials and how
the response is read, and the printer writes it as an object literal ([the request
type](operations.md#the-request-type)).

## Formatting

Go can call no TypeScript formatter in process, and `Generate` does no I/O. So the printer lays out
canonical code itself, and the gate holds each golden to the formatter at a pinned version ([the
output builds](../../verification.md#the-output-builds)), as [Kotlin's
does](../kotlin/overview.md#formatting). The layout is Prettier's at a width of 120, which
`package.json` states under `prettier` for an owner whose tools run it.

The printer needs few rules, since it writes few constructs. A throwaway one, knowing in 135 lines
of Go how a union, an intersection, a map, a member and an argument list break past the width, wrote
the golden spec's 620 files, 305,851 lines, and Prettier 3.10.3 changed none.

## The build check

Two toolchains, `node` and the package's own compiler, and two checks. The compiler is `typescript`
from 6.0 in the package's `devDependencies`, so it is probed there, by `npm pkg get
devDependencies.typescript`, as [a row's module](#the-package) is: `npx` finds none before the first
`npm install` and can fetch a package of another author's named `tsc`. The checks are `npm install`,
marked `Setup`, and `npx tsc --noEmit`, which after it runs the package's own. The generated
`tsconfig.json` turns on `strict`, `exactOptionalPropertyTypes`, `noUncheckedIndexedAccess`,
`verbatimModuleSyntax` and `isolatedDeclarations`. The last makes every exported signature state its
type, so the compiler an owner builds with decides nothing in the declaration files.

The golden spec's types and methods, over a stand-in for the runtime, compiled under those settings
with no error: in 0.7 s and 0.37 GB with 7.1.2, and 5.0 s and 0.59 GB with 6.0.3, declaration files
written. So the gate can build it on every pull request.

## Merging and surface extraction

Go links no parser of TypeScript: 6.0.3's is JavaScript, and 7.1.2's a native program behind a
JavaScript interface. So a merge adapter would be a helper the engine runs under Node.js. Until one
exists the target merges nothing
([capabilities](../../contract/registry.md#a-capability-an-interface-shows)): a file is written and
pruned whole, by its digest ([write /
integrate](../../write-integrate.md#a-file-is-reconciled-by-its-digest)).

The surface a later version is compared by is what the package's entries export, read from the
declaration files `tsc` writes ([surface verification](../../surface-verification.md)). The
extractor's library is open. The two versions export different interfaces to the compiler, and which
one it uses is settled when the extractor is built (M4).

Types are structural, so severity follows the side a type is on, and a caller's `in`, `typeof` or
spread can fail on a change that leaves every name in place. So **a change this list does not name,
and no row of the shared table calls none, is breaking on TypeScript**, a wrong *breaking* costing a
version number and a wrong *additive* a caller's build. Each was compiled against a caller's program
with 5.0.4 and 7.1.2. Additive are:

- **A declaration, a method, an optional argument or a deprecation mark added**, a member of
  `CallOptions` or `ClientOptions` and a client's member for a new group among them, **and an
  argument renamed**.
- **A member's or an argument's type widened, or either made optional, where it is only sent**, a
  value added to an enum or a variant to a union that a request alone holds among them, and **a
  `null` or an `undefined` lost where a type is only read**.
- **A member added**, optional, or required where the type is only read and no write shape is an
  alias of it, unless it widens the index signature of a typed catch-all where that is read, is the
  first of a model that had none, whose index signature goes, or a variant of an untagged union is
  or holds the type, at any depth, and another names the member at that position: reading
  `series["Chrome"]!.map(…)` and `"segments" in r ? r.language : ""` each stopped compiling
  (`TS2339`). **A response member made required** is additive where no write shape is an alias of
  its type.
- **A `readOnly` member added**, with the same exceptions, to a model whose write shape is already a
  type of its own ([a shape per lifecycle](models.md#a-shape-per-lifecycle)).
- **A value added to an open enum of two or more**, and **a variant added to an open tagged union**
  that owns a tag and declares each member all the others do, which a caller reads before it tells
  them apart: for each a `switch` already needs its `default`.
- **A variant added to an open untagged union** that is an object, every member stated and none
  named by another variant of it or of a union it is a variant of.

Additive is a verdict and no promise that every program compiles. Each of these fails one that must
name every member, value or variant, as a `Record` over them, a table of handlers or a test's
fixture does, one that hands a value one declaration reads to another declaration's type, as an
enum's read from a `GET` and sent in a `PUT` that declares its own, or what is left of a union to a
function, and one that reads a member of what is left, reads what it built to send, sets a default
ahead of a spread, or deletes a member. Each such type's documentation says that it grows.

So these are breaking, among others: an enum's second member where the enum is read and was its one
member's literal ([enums](types.md#enums)) and a `switch` over it has no `default` (`TS2366`); a
required member added to a type a caller sends, which each caller's literal then lacks (`TS2739`),
as the golden spec's `builds_CreateWorkerRequest` gained two in a month; a model's first `readOnly`
member, which gives its write shape a type of its own, so a value read and sent back is refused
(`TS2375`); a variant that is a string, a map or a model with a catch-all added to an untagged union
that is read, beside which `in` no longer compiles or reads its member as `unknown`; a response
member turned optional and a request member removed; and an operation with no input but its path's
gaining one, whose `params` argument goes ahead of `options` and breaks a caller passing `options`.
