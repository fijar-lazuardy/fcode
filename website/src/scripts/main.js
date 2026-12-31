document.querySelectorAll(".row select").forEach((s) => {
  const sync = () => {
    s.closest(".row").dataset.a = s.value;
  };
  s.addEventListener("change", sync);
  sync();
});

document.querySelectorAll(".cmd button").forEach((b) => {
  // The first span is the visible word; the rest of the button names which command.
  const label = b.firstElementChild;
  b.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(b.previousElementSibling.textContent);
      label.textContent = "Copied";
    } catch {
      getSelection().selectAllChildren(b.previousElementSibling);
      label.textContent = "Press Ctrl+C";
    }
    setTimeout(() => {
      label.textContent = "Copy";
    }, 1800);
  });
});
