# Naming in TypeScript

## Named declarations

Types, client classes, methods, a client's member for each group, positional arguments, entries and
files are named by [the shared rules](../../refine/naming.md). Everything a value holds is not: a
member, a request's field, an enum's value, a tag and a scheme's name are each the text the document
writes, quoted where that is no identifier ([a member's
name](models.md#member-names)).

| Role | Convention | Leading word |
|---|---|---|
| a type, a client class | every word capitalized: `ZoneSettings` | `Type` |
| a method, a function, a client's member for a group | the first word lower: `listZones` | `call` |
| a positional argument | the first word lower: `accountId` | `arg` |

Each reads a word's source spelling for its letter case, so `OAuth` stays `OAuth`. The table of
acronyms is empty in version 1: `accountId`, `apiUrl`. The platform's own names settle nothing,
`XMLHttpRequest` writing one acronym each way.

## Characters

TypeScript takes a combining mark after an identifier's first character, so `café` spelled with
U+0301 keeps its mark, where Go writes it by name. What it refuses differs by version. Of the
letters, marks and digits of Unicode 17.0.0 past ASCII:

| | Letters refused | Marks refused after the first character | Digits refused |
|---|---|---|---|
| `tsc` 5.0.4 | 20,030 | 288 | 140 |
| `tsc` 5.9.3, 6.0.3 | 8,947 | 106 | 90 |
| `tsc` 7.1.2 | 9,143 in all | | |
| Node.js 22.24.0 | 1 | 13 | 0 |

The declarations are read by 5.0, so what 5.0.4 refuses is what a role cannot hold, and each such
character is [written by its
name](../../refine/naming.md#a-character-a-target-cannot-write-is-written-by-its-name). A name that
would begin with a digit or a mark takes the leading word. Only a name is held to this: a quoted
member holds any text.

## Reserved names

Each scope compares names exactly, but the entries' and the files', which are paths and compare by
[the path fold](../../emit/rules.md). A name that meets a reserved one takes a trailing underscore.

- **The entries**: `runtime`, `shared` and `index`, and each Windows device name.
- **The files and folders** beneath `src`: `index`, `client`, `models`, `shared`, `units` and
  `internal`, and each Windows device name; a partition's folder and a group's file meet there as
  two entries do.
- **A unit's types and functions**: `Client`, `ClientOptions` and `connect` in the root, `Receiver`
  in the unit holding a service's receiver ([operations the API
  sends](operations.md#operations-the-api-sends)), and `Promise` in every unit
  ([globals](#globals)).
- **`ClientOptions`' members**: what the target declares there, `auth`, `server`, `variables`,
  `baseURL`, `transport`, `hook`, `application` and each policy member a caller sets. A client
  setting is a member under its wire name, as a request's field is, and one that meets a reserved
  name or a setting of its name in another location takes what a field of `<Operation>Params` takes
  ([the request type](operations.md#the-request-type)).
- **A receiver's response type's members**: `body`, `status` and `toResponse`, to which a header's
  yields.
- **A client class's members**: `constructor`, which a class may declare once and never as an
  accessor; `then`; and `withOptions` on `Client`. A keyword is free here, so an operation `delete`
  is `client.zones.delete(id)`.
- **A function's arguments**: every word a module's strict mode reserves, `await`, `yield`, `let`
  and `static` among them; `arguments` and `eval`; and what the body writes, `params`, `options`,
  `internal` and the operation's record.

`then` is reserved because `await` calls it. An async function returning a client whose operation
was named `then` resolved to what that operation passed on, and never to the client (Node.js
22.24.0). A member named `then` in a body is safe: it holds JSON, which is never a function.

## Globals

A type of the document's may be named for a global, `Error`, `Date`, `Record` or `Response`, and
keeps its name. It hides the global in the module declaring it and in a caller's file importing it,
so generated code writes none of them: a list is `T[]` and a map an index signature, and a type of
the platform's that a signature needs is an alias of the runtime's, `runtime.File` for `Blob`,
`runtime.InboundRequest` and `runtime.OutboundResponse` for the web's `Request` and `Response`, and
`runtime.Source<T>` for `AsyncIterable<T>`. Such a type
compiled beside its uses on 5.0.4, 6.0.3 and 7.1.2.

`Promise` is the exception and is reserved. Every method returns one, and an async function's return
type must be the global: beside a type so named it fails (`TS2315`).

A caller that needs both writes `import type { Error as ApiProblem }`.

## Imports

A generated file imports other files whole, each under a name of the target's:
`import type * as models from "./models.js"`. A reference is `models.ManagedBy`, so an imported name
never meets a declared one, and the lower-case names meet no type.

## Files and entries

An entry's name and a file's are rendered as [Go renders a
package's](../go/naming.md#package-directories), by `ident.RenderPathSegment`: the words joined, folded, in
ASCII. A group `Zero Trust` is `src/zerotrust.ts`, and with `SplitByGroup` the entry
`<package>/zerotrust`. A name beginning with a digit takes no leading word there, since a path may
begin with one.
