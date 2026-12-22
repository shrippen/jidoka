/* The board (O1), client side: the filter and the click on a tile.
   Loaded as a module, so its names stay in this file. */
var d = document;

// Tiles carry data-kind, data-tags and data-attn. The choice lives in the
// address, so it survives a reload and the way back:
//   /#show=attn&tag=a&tag=b
var KINDS = ["all", "attn", "job", "watch"];
var pick = read();

function read() {
  var q = new URLSearchParams(location.hash.slice(1));
  var kind = q.get("show");
  return { kind: KINDS.indexOf(kind) >= 0 ? kind : KINDS[0], tags: q.getAll("tag") };
}

// Replaces the entry, no history per click; the default has no hash.
function write() {
  var q = new URLSearchParams();
  if (pick.kind !== KINDS[0]) {
    q.set("show", pick.kind);
  }
  pick.tags.forEach(function (tag) { q.append("tag", tag); });

  var hash = q.toString();
  history.replaceState(history.state, "", location.pathname + location.search + (hash ? "#" + hash : ""));
}

// A tag that no job carries any more has no button to take it back, and
// would hide every tile, the failed ones too.
function dropGone(board) {
  var there = [].map.call(board.querySelectorAll("[data-tag]"), function (b) { return b.getAttribute("data-tag"); });
  var kept = pick.tags.filter(function (tag) { return there.indexOf(tag) >= 0; });

  if (kept.length !== pick.tags.length) {
    pick.tags = kept;
    write();
  }
}

// The 15 s poll swaps the whole board, so this runs again after every swap.
function showBoard() {
  var board = d.getElementById("board");
  if (!board) {
    return;
  }

  dropGone(board);

  [].forEach.call(board.querySelectorAll("[data-filter]"), function (b) {
    b.setAttribute("aria-pressed", String(b.getAttribute("data-filter") === pick.kind));
  });
  [].forEach.call(board.querySelectorAll("[data-tag]"), function (b) {
    b.setAttribute("aria-pressed", String(pick.tags.indexOf(b.getAttribute("data-tag")) >= 0));
  });

  var shown = 0;
  [].forEach.call(board.querySelectorAll(".board-tile"), function (t) {
    var own = (t.getAttribute("data-tags") || "").split(" ");
    var ok = true;
    if (pick.kind === "attn") {
      ok = t.hasAttribute("data-attn");
    } else if (pick.kind !== "all") {
      ok = t.getAttribute("data-kind") === pick.kind;
    }
    if (ok && pick.tags.length) {
      ok = pick.tags.some(function (tag) { return own.indexOf(tag) >= 0; });
    }
    t.hidden = !ok;
    shown += ok ? 1 : 0;
  });

  var none = board.querySelector(".board-none");
  if (none) {
    none.hidden = shown !== 0;
  }
}

function choose() {
  write();
  showBoard();
}

d.addEventListener("click", function (e) {
  var el = e.target.closest ? e.target : e.target.parentElement;
  if (!el) {
    return;
  }

  var kind = el.closest("[data-filter]");
  if (kind) {
    pick.kind = kind.getAttribute("data-filter");
    choose();
    return;
  }

  var tag = el.closest("[data-tag]");
  if (tag) {
    var name = tag.getAttribute("data-tag"), at = pick.tags.indexOf(name);
    if (at >= 0) {
      pick.tags.splice(at, 1);
    } else {
      pick.tags.push(name);
    }
    choose();
    return;
  }

  // A tile opens its job; links, buttons and forms inside it keep their own job.
  var tile = el.closest(".board-tile[data-href]");
  if (tile && !el.closest("a, button, form")) {
    location.href = tile.getAttribute("data-href");
  }
});

// A button of the board comes back to it: the redirect keeps the hash of
// the address it was sent to.
d.addEventListener("submit", function (e) {
  var form = e.target;
  if (form.closest("#board")) {
    form.setAttribute("action", form.getAttribute("action").split("#")[0] + location.hash);
  }
});

d.addEventListener("DOMContentLoaded", showBoard);
d.addEventListener("htmx:afterSwap", showBoard);
window.addEventListener("hashchange", function () {
  pick = read();
  showBoard();
});
