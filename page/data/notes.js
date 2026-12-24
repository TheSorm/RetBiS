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

// How long each slot's buff lasts (page/slot_times.json, filled by hand: read only), in seconds, "permanent" for an
// aura. kind is the file's section ("buffs", "consumes"); a slot missing there, a name no slot has, or a time that is
// neither stops the build.
function readSlotTimes(kind, slots) {
  const name = "slot_times.json";
  const times = JSON.parse(fs.readFileSync(path.join(__dirname, "..", name), "utf8"))[kind] || {};
  for (const n of Object.keys(times)) if (!slots.includes(n)) throw new Error(`${name}: no ${kind} slot named ${n}`);
  for (const n of slots) {
    const t = times[n]?.time;
    if (t !== "permanent" && !(Number.isFinite(t) && t >= 0)) throw new Error(`${name}: ${kind} slot ${n} needs a time in seconds or "permanent"`);
  }
  return Object.fromEntries(slots.map(n => [n, times[n].time]));
}

module.exports = { readNotes, readSlotTimes };
