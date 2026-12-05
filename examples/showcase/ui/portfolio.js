// The portfolio: cards from the list Go returns, a filter by category,
// and a details dialog per card.
(() => {
  const grid = document.getElementById("grid");
  const badge = { core: "primary", companion: "info", widgets: "success", apps: "warning" };

  const card = (repo) => {
    const col = document.createElement("div");
    col.className = "col";
    col.dataset.category = repo.category;
    col.innerHTML = `
      <div class="card h-100 border-0 shadow-sm repo-card">
        <img class="card-img-top" alt="" />
        <div class="card-body">
          <span class="badge rounded-pill mb-2"></span>
          <h2 class="h5 card-title"></h2>
          <p class="card-text text-body-secondary"></p>
        </div>
        <div class="card-footer bg-transparent border-0 pb-3">
          <button type="button" class="btn btn-sm btn-outline-primary">Details <i class="bi bi-arrow-right"></i></button>
        </div>
      </div>`;
    col.querySelector("img").src = `cover/${repo.name}.svg`;
    const b = col.querySelector(".badge");
    b.textContent = repo.category;
    b.classList.add(`text-bg-${badge[repo.category] || "secondary"}`);
    col.querySelector("h2").textContent = repo.name;
    col.querySelector("p").textContent = repo.summary;
    col.querySelector("button").addEventListener("click", () => showDetails(repo));
    return col;
  };

  const dialog = document.getElementById("details");
  const showDetails = (repo) => {
    dialog.querySelector("img").src = `cover/${repo.name}.svg`;
    dialog.querySelector(".modal-title").textContent = repo.name;
    dialog.querySelector(".repo-path").textContent = `github.com/go-gui-org/${repo.name}`;
    dialog.querySelector(".details-text").textContent = repo.details;
    bootstrap.Modal.getOrCreateInstance(dialog).show();
  };

  document.getElementById("filters").addEventListener("click", (event) => {
    const button = event.target.closest("[data-filter]");
    if (!button) return;
    for (const b of document.querySelectorAll("#filters .btn")) b.classList.toggle("active", b === button);
    const filter = button.dataset.filter;
    for (const col of grid.querySelectorAll("[data-category]")) {
      col.classList.toggle("d-none", filter !== "all" && col.dataset.category !== filter);
    }
  });

  if (!window.gogui) return;
  gogui
    .call("repos")
    .then((repos) => {
      document.getElementById("loading").remove();
      grid.append(...repos.map(card));
    })
    .catch((err) => {
      document.getElementById("loading").textContent = "Go did not answer: " + err.message;
    });
})();
