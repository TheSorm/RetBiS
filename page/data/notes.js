// A value page's hand-written notes (page/<name>, filled by hand: read only), by row name. A note on a name the run
// does not hold stops the build; how_to is the file's own instructions.
const fs = require("fs");
const path = require("path");

function readNotes(name, known, kind) {
  const file = path.join(__dirname, "..", name);
  const notes = fs.existsSync(file) ? JSON.parse(fs.readFileSync(file, "utf8")) : {};
  for (const n of Object.keys(notes)) if (n !== "how_to" && !known.has(n)) throw new Error(`${name}: no ${kind} named ${n}`);
  return notes;
}

module.exports = { readNotes };
