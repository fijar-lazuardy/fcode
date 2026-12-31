document.querySelectorAll(".row select").forEach((s) => {
  const sync = () => {
    s.closest(".row").dataset.a = s.value;
  };
  s.addEventListener("change", sync);
  sync();
});

document.querySelectorAll(".cmd button").forEach((b) =>
  b.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(b.previousElementSibling.textContent);
      b.textContent = "Copied";
    } catch {
      getSelection().selectAllChildren(b.previousElementSibling);
      b.textContent = "Press Ctrl+C";
    }
    setTimeout(() => {
      b.textContent = "Copy";
    }, 1800);
  }),
);
