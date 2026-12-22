/* A form with data-confirm="question" is sent only after a yes in the
   dialog #confirm (base.html). Without script it is sent at once. */
(function () {
  "use strict";
  var d = document;

  // The form that got its yes passes the listener below once.
  var passed = null;

  // Delegated: forms swapped in later ask too.
  d.addEventListener("submit", function (e) {
    var form = e.target, box = d.getElementById("confirm");
    if (form === passed || !form.hasAttribute("data-confirm") || !box || !box.showModal) {
      passed = null;
      return;
    }
    e.preventDefault();

    var button = e.submitter;
    var yes = box.querySelector('[value="ok"]');
    d.getElementById("confirm-question").textContent = form.getAttribute("data-confirm");
    yes.textContent = button.textContent;

    // Escape closes without a value: the last answer must not count again.
    box.returnValue = "";
    box.onclose = function () {
      if (box.returnValue !== "ok") {
        return;
      }
      passed = form;
      form.requestSubmit(button);
    };
    box.showModal();
  });
})();
