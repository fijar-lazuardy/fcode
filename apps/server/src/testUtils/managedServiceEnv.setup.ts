// Agents inside a running T3 server inherit its home; CI has none.
delete process.env.T3CODE_HOME;
