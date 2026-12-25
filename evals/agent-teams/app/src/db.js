import * as NodeSqlite from "node:sqlite";

export function openDatabase(file) {
  const db = new NodeSqlite.DatabaseSync(file);
  db.exec("CREATE TABLE IF NOT EXISTS notes (id INTEGER PRIMARY KEY, text TEXT NOT NULL)");
  return {
    list: () => db.prepare("SELECT id, text FROM notes ORDER BY id").all(),
    add: (text) =>
      Number(db.prepare("INSERT INTO notes (text) VALUES (?)").run(text).lastInsertRowid),
    remove: (id) => db.prepare("DELETE FROM notes WHERE id = ?").run(id).changes > 0,
  };
}
