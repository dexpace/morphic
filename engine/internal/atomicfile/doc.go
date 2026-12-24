// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package atomicfile replaces a file's content atomically: the new content is
// written to a temporary file beside the destination, flushed, and renamed over
// it, so a reader sees the whole previous content or the whole new one, and a
// failure, or a cancellation before the rename, leaves the previous content.
//
// Replace writes through github.com/google/renameio/v2, which names the
// temporary file at random; Replace sets its place and mode. ReplaceInRoot
// writes under an os.Root through the temporary name its caller picks, so its
// caller can find what a cut replace left. renameio builds for no Windows
// target, so neither does this package.
package atomicfile
