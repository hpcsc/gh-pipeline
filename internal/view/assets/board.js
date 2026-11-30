(function () {
  "use strict";

  var firstSeenAt = new WeakMap();
  var zoneNames = new Intl.DateTimeFormat(undefined, { timeZoneName: "short" });
  var leastZoom = 0.1;
  var mostZoom = 4;
  var pixelsBeforeMove = 4;
  var selections = 0;

  function twoDigits(value) {
    return value < 10 ? "0" + value : String(value);
  }

  function durationText(seconds) {
    if (seconds < 60) {
      return seconds + "s";
    }
    if (seconds < 60 * 60) {
      return Math.floor(seconds / 60) + "m " + twoDigits(seconds % 60) + "s";
    }
    return Math.floor(seconds / (60 * 60)) + "h " + twoDigits(Math.floor((seconds % (60 * 60)) / 60)) + "m";
  }

  function countDurations() {
    var now = performance.now();
    document.querySelectorAll("[data-seconds]").forEach(function (duration) {
      if (!firstSeenAt.has(duration)) {
        firstSeenAt.set(duration, now);
      }
      var seconds = Number(duration.getAttribute("data-seconds")) + Math.floor((now - firstSeenAt.get(duration)) / 1000);
      duration.textContent = durationText(seconds);
    });
  }

  function zoneNameAt(at) {
    return zoneNames.formatToParts(at).find(function (part) {
      return part.type === "timeZoneName";
    }).value;
  }

  function timeText(at) {
    return at.getFullYear() + "-" + twoDigits(at.getMonth() + 1) + "-" + twoDigits(at.getDate()) + " " +
      twoDigits(at.getHours()) + ":" + twoDigits(at.getMinutes()) + " " + zoneNameAt(at);
  }

  function showTimes() {
    document.querySelectorAll("time[datetime]").forEach(function (shown) {
      var at = new Date(shown.getAttribute("datetime"));
      if (!isNaN(at.getTime())) {
        shown.textContent = timeText(at);
      }
    });
  }

  function showConnectionLost(lost) {
    var note = document.getElementById("connection-lost");
    if (note) {
      note.hidden = !lost;
    }
  }

  function zoomOf(graph) {
    return graph.getBoundingClientRect().width / graph.viewBox.baseVal.width;
  }

  function markMovable(frame) {
    frame.classList.toggle("movable", frame.scrollWidth > frame.clientWidth || frame.scrollHeight > frame.clientHeight);
  }

  function showZoom(frame) {
    var level = document.getElementById("zoom-level");
    var graph = frame.querySelector(".graph");
    if (!level || !graph || !frame.clientWidth) {
      return;
    }
    level.textContent = Math.round(zoomOf(graph) * 100) + " %";
    level.hidden = false;
  }

  function onScrollBar(frame, event) {
    var box = frame.getBoundingClientRect();
    return event.clientX - box.left - frame.clientLeft >= frame.clientWidth ||
      event.clientY - box.top - frame.clientTop >= frame.clientHeight;
  }

  function zoomGraph(frame, graph, zoom, clientX, clientY) {
    var before = graph.getBoundingClientRect();
    var zoomBefore = before.width / graph.viewBox.baseVal.width;
    var shown = Math.min(mostZoom, Math.max(leastZoom, zoom));
    var x = (clientX - before.left) / zoomBefore;
    var y = (clientY - before.top) / zoomBefore;
    var control = document.querySelector('input[name="zoom"]:checked');
    if (control) {
      control.checked = false;
    }
    frame.style.setProperty("--zoom", String(shown));
    var after = graph.getBoundingClientRect();
    frame.scrollLeft += after.left + x * shown - clientX;
    frame.scrollTop += after.top + y * shown - clientY;
    showZoom(frame);
    markMovable(frame);
  }

  function moveAndZoomTheGraph(frame) {
    var start = null;
    var moved = false;
    var zoomAtGestureStart = 0;

    frame.addEventListener("pointerenter", function () {
      markMovable(frame);
    });
    frame.addEventListener("pointerdown", function (event) {
      moved = false;
      if (event.pointerType !== "mouse" || event.button !== 0 || !frame.classList.contains("movable") || onScrollBar(frame, event)) {
        return;
      }
      start = { x: event.clientX, y: event.clientY, left: frame.scrollLeft, top: frame.scrollTop, pointer: event.pointerId };
    });
    frame.addEventListener("pointermove", function (event) {
      if (!start || event.pointerId !== start.pointer) {
        return;
      }
      var dx = event.clientX - start.x;
      var dy = event.clientY - start.y;
      if (!moved && Math.abs(dx) < pixelsBeforeMove && Math.abs(dy) < pixelsBeforeMove) {
        return;
      }
      if (!moved) {
        moved = true;
        frame.setPointerCapture(event.pointerId);
        frame.classList.add("moving");
      }
      frame.scrollLeft = start.left - dx;
      frame.scrollTop = start.top - dy;
    });
    function stop() {
      start = null;
      frame.classList.remove("moving");
      if (moved) {
        setTimeout(function () {
          moved = false;
        }, 0);
      }
    }
    frame.addEventListener("pointerup", stop);
    frame.addEventListener("pointercancel", stop);
    frame.addEventListener("click", function (event) {
      if (moved) {
        event.preventDefault();
        event.stopPropagation();
      }
    }, true);
    frame.addEventListener("dragstart", function (event) {
      if (frame.classList.contains("movable")) {
        event.preventDefault();
      }
    });

    frame.addEventListener("wheel", function (event) {
      var graph = frame.querySelector(".graph");
      if (!graph || !(event.ctrlKey || event.metaKey)) {
        return;
      }
      event.preventDefault();
      var pixels = event.deltaY * (event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? frame.clientHeight : 1);
      // A pinch sends a few pixels in each event, and a mouse wheel sends about 100 for each notch
      var step = Math.max(-0.15, Math.min(0.15, pixels / 100));
      zoomGraph(frame, graph, zoomOf(graph) * Math.exp(-step), event.clientX, event.clientY);
    }, { passive: false });

    // Safari sends a pinch as gesture events, not as wheel events with ctrlKey
    frame.addEventListener("gesturestart", function (event) {
      var graph = frame.querySelector(".graph");
      if (graph) {
        event.preventDefault();
        zoomAtGestureStart = zoomOf(graph);
      }
    });
    frame.addEventListener("gesturechange", function (event) {
      var graph = frame.querySelector(".graph");
      if (graph && zoomAtGestureStart) {
        event.preventDefault();
        zoomGraph(frame, graph, zoomAtGestureStart * event.scale, event.clientX, event.clientY);
      }
    });
    frame.addEventListener("gestureend", function () {
      zoomAtGestureStart = 0;
    });

    document.addEventListener("change", function (event) {
      if (event.target.name !== "zoom") {
        return;
      }
      frame.style.removeProperty("--zoom");
      showZoom(frame);
      markMovable(frame);
    });
    document.addEventListener("htmx:oobAfterSwap", function () {
      showZoom(frame);
    });
    new ResizeObserver(function () {
      showZoom(frame);
      markMovable(frame);
    }).observe(frame);
  }

  function selectionAddress(link) {
    var shown = document.querySelector("#commit-header .sha");
    var address = new URL(link.getAttribute("href"), location.href);
    var page = /^\/repositories\/[^/]+\/[^/]+\/commits\/([0-9a-f]+)(\/(runs|jobs)\/[0-9]+)?$/.exec(address.pathname);
    if (!shown || address.origin !== location.origin || !page || page[1] !== shown.textContent) {
      return "";
    }
    return address.pathname + address.search;
  }

  function showSelection(follow, address, push) {
    var selection = ++selections;
    follow.setAttribute("hx-get", address);
    htmx.process(follow);
    fetch(address).then(function (response) {
      if (response.status !== 200) {
        throw new Error("the board answered " + response.status);
      }
      return response.text();
    }).then(function (page) {
      if (selection !== selections) {
        return;
      }
      var focused = document.activeElement;
      htmx.swap(follow, page, { swapStyle: "none" }, { selectOOB: follow.getAttribute("hx-select-oob") });
      if (push) {
        history.pushState({ selection: address }, "", address);
      }
      var selected = document.querySelector('#graph a[aria-current="true"]');
      if (focused && !document.contains(focused) && selected) {
        selected.focus({ preventScroll: true });
      }
    }).catch(function () {
      if (selection === selections) {
        location.assign(address);
      }
    });
  }

  function selectWithNoLoad(event) {
    var link = event.target.closest("a[href]");
    var follow = document.getElementById("follow");
    if (event.defaultPrevented || event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey ||
      !link || !follow || !window.htmx) {
      return;
    }
    var address = selectionAddress(link);
    if (!address) {
      return;
    }
    event.preventDefault();
    showSelection(follow, address, address !== location.pathname + location.search);
  }

  var graphFrame = document.querySelector(".frame");
  if (graphFrame) {
    moveAndZoomTheGraph(graphFrame);
  }
  document.addEventListener("click", selectWithNoLoad);
  window.addEventListener("popstate", function () {
    var follow = document.getElementById("follow");
    if (follow && window.htmx) {
      showSelection(follow, location.pathname + location.search, false);
    }
  });
  countDurations();
  setInterval(countDurations, 1000);
  document.addEventListener("htmx:oobAfterSwap", countDurations);
  document.addEventListener("htmx:oobAfterSwap", showTimes);
  document.addEventListener("htmx:sseError", function () {
    showConnectionLost(true);
  });
  document.addEventListener("htmx:sseOpen", function () {
    showConnectionLost(false);
  });
  showTimes();
})();
