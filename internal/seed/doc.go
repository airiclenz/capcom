// Package seed holds the base set of Knowledge Notes that capcom ships: rules that hold in any
// repository, written as markdown files and embedded in the binary. The files sit in the directory
// notes in a store's Knowledge layout: one root Note file, and the Notes below it in the directory
// named after their parent. A Note is added to the set, or dropped from it, by adding or deleting a
// file there; no Go file names a Note of the set.
//
// The file known-texts.txt lists every text capcom has ever shipped for a Note, one `<id> <hash>`
// on each line, with the Hash of the text. A new Note file, and every change to a Note's title or
// body, needs its line there: a test fails and prints the line to add. A line is never removed or
// changed, also when the Note's file is deleted, since stores still hold Notes seeded with that
// text. Set.IsKnownText says whether a hash is on the list for an id.
//
// Load reads the embedded set and its list. LoadFS reads a set from any file system, and
// LoadFSWithKnownTexts gives it known texts too, so a caller's tests can load a made-up one. All
// check the whole set and fail naming the file that breaks it. A Set answers with its root Note,
// with every Note root first, and with one Note by its id.
//
// A Note that capcom seeds carries two Labels, built by Set.Labels: `seed:<root id>` marks it as
// seeded, which Set.IsSeeded reports, and `seed-text:<version>:<hash>` records the Hash of the
// title and body it was seeded with. Set.State holds the store's Note of an id against the set's:
// Same when the text is the set's, Outdated when it is still the text it was seeded with and that
// text is on the list of known texts, Newer when it is still the text it was seeded with but the
// list lacks it, since a later capcom seeded it, and Differs when it was edited or was never
// seeded. Set.Relabel gives the Labels of an Outdated Note once its text is replaced by the set's.
package seed
