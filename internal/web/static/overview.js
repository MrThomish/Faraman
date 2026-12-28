// Lets the blocks of the overview be dragged by their handle, to another place
// or to the bin. Without this script, the handle opens a menu that does the
// same: the server decides, here as there.
"use strict";
{
  const grid = document.querySelector(".sources");
  const bin = document.querySelector("#bin");
  const root = document.documentElement;
  let drag = null;

  // The page is loaded again after each change. It comes back to the same
  // height, unless what has the focus is elsewhere.
  const query = new URLSearchParams(location.search);
  if (query.has("did")) {
    if (query.has("y")) scrollTo(0, Number(query.get("y")) || 0);
    requestAnimationFrame(() => document.querySelector("[autofocus]")?.scrollIntoView({ block: "nearest" }));
    // Refreshing must not tell again what was done.
    history.replaceState(null, "", "/");
  }
  const add = (form, name, value) => {
    const input = document.createElement("input");
    input.type = "hidden";
    input.name = name;
    input.value = value;
    form.append(input);
  };
  document.addEventListener("submit", (event) => {
    if (event.target.getAttribute("action") === "/layout") add(event.target, "y", Math.round(scrollY));
  });
  const send = (fields) => {
    const form = document.createElement("form");
    form.method = "post";
    form.action = "/layout";
    form.hidden = true;
    for (const [name, value] of Object.entries(fields)) add(form, name, value);
    add(form, "y", Math.round(scrollY));
    document.body.append(form);
    form.submit();
  };

  // --- menus: a click elsewhere, Escape or leaving with Tab closes them

  const menus = [...document.querySelectorAll(".handle, .add")];
  const close = (except) => menus.forEach((m) => m === except || (m.open = false));
  document.addEventListener("click", (event) => close(event.target.closest(".handle, .add")));
  for (const menu of menus) {
    menu.addEventListener("toggle", () => menu.open && menu.lastElementChild.scrollIntoView({ block: "nearest" }));
    menu.addEventListener("focusout", (event) => {
      if (event.relatedTarget && !menu.contains(event.relatedTarget)) menu.open = false;
    });
    menu.addEventListener("keydown", (event) => {
      if (event.key !== "Escape" || !menu.open) return;
      menu.open = false;
      menu.querySelector("summary").focus();
    });
  }

  // --- dragging

  const inside = (r) => drag.x >= r.left && drag.x <= r.right && drag.y >= r.top && drag.y <= r.bottom;

  const unmark = () => grid.querySelectorAll(".drop").forEach((b) => b.classList.remove("drop", "after", "beside"));

  // aim finds where the block would go, and shows it with a bar.
  const aim = () => {
    unmark();
    drag.to = null;
    drag.binned = inside(bin.getBoundingClientRect());
    bin.classList.toggle("over", drag.binned);
    if (drag.binned) return;
    const blocks = [...grid.children];
    let near = null;
    let best = Infinity;
    for (const block of blocks) {
      const r = block.getBoundingClientRect();
      const far = Math.hypot(Math.max(r.left - drag.x, 0, drag.x - r.right), Math.max(r.top - drag.y, 0, drag.y - r.bottom));
      if (far < best) [best, near] = [far, block];
    }
    const r = near.getBoundingClientRect();
    // Blocks that share a line are entered from the side, others from above.
    const beside = r.width < grid.clientWidth * 0.6;
    const after = beside ? drag.x > r.left + r.width / 2 : drag.y > r.top + r.height / 2;
    const from = blocks.indexOf(drag.block);
    let to = blocks.indexOf(near) + (after ? 1 : 0);
    if (to > from) to--;
    if (to === from) return;
    drag.to = to;
    near.classList.add("drop");
    near.classList.toggle("after", after);
    near.classList.toggle("beside", beside);
  };

  const follow = () => {
    drag.ghost.style.left = `${drag.x - drag.ghost.offsetWidth + 24}px`;
    drag.ghost.style.top = `${drag.y - 24}px`;
  };

  // Near an edge of the window, the page scrolls by itself.
  const scroll = () => {
    if (!drag?.ghost) return;
    const edge = 72;
    const up = edge - drag.y;
    const down = drag.y - (innerHeight - edge);
    if (up > 0) scrollBy(0, -Math.ceil(up / 5));
    else if (down > 0 && !drag.binned) scrollBy(0, Math.ceil(down / 5));
    aim();
    requestAnimationFrame(scroll);
  };

  const begin = () => {
    close();
    const { width } = drag.block.getBoundingClientRect();
    drag.ghost = drag.block.cloneNode(true);
    drag.ghost.querySelectorAll("[id]").forEach((e) => e.removeAttribute("id"));
    drag.ghost.removeAttribute("aria-labelledby");
    drag.ghost.setAttribute("aria-hidden", "true");
    drag.ghost.inert = true;
    drag.ghost.classList.add("ghost");
    drag.ghost.style.width = `${Math.min(width, 380)}px`;
    drag.block.classList.add("moving");
    root.classList.add("dragging");
    bin.hidden = false;
    document.body.append(drag.ghost);
    // The grid stays in place, so that it can hold the pointer until the end.
    grid.setPointerCapture(drag.pointer);
    follow();
    scroll();
  };

  const stop = () => {
    const done = drag;
    drag = null;
    if (!done?.ghost) return null;
    done.ghost.remove();
    done.block.classList.remove("moving");
    root.classList.remove("dragging");
    bin.hidden = true;
    unmark();
    return done;
  };

  if (grid) {
    grid.addEventListener("pointerdown", (event) => {
      const handle = event.target.closest(".handle > summary");
      if (!handle || drag || event.button !== 0 || !event.isPrimary) return;
      drag = { block: handle.closest("section"), pointer: event.pointerId, x: event.clientX, y: event.clientY };
    });
    document.addEventListener("pointermove", (event) => {
      if (event.pointerId !== drag?.pointer) return;
      // A hand that shakes a little still clicks.
      if (!drag.ghost && Math.hypot(event.clientX - drag.x, event.clientY - drag.y) < 6) return;
      [drag.x, drag.y] = [event.clientX, event.clientY];
      if (drag.ghost) follow();
      else begin();
    });
    document.addEventListener("pointerup", (event) => {
      if (event.pointerId !== drag?.pointer) return;
      if (drag.ghost) {
        aim();
        // The end of a drag is not a click on the handle.
        const ignore = (click) => {
          click.preventDefault();
          click.stopPropagation();
        };
        addEventListener("click", ignore, { capture: true, once: true });
        setTimeout(() => removeEventListener("click", ignore, true));
      }
      const done = stop();
      if (!done) return;
      const block = done.block.dataset.block;
      if (done.binned) {
        done.block.remove();
        send({ do: "remove", block });
      } else if (done.to !== null) {
        done.block.remove();
        grid.insertBefore(done.block, grid.children[done.to] ?? null);
        send({ do: "move", block, to: done.to });
      }
    });
    document.addEventListener("pointercancel", (event) => event.pointerId === drag?.pointer && stop());
    document.addEventListener("keydown", (event) => event.key === "Escape" && stop());
  }
}
