// Passkeys for Foundry (contrib/passkeys). It wires the elements with
// data-passkey="login" or data-passkey="register".
(function () {
  "use strict";
  var script = document.currentScript;
  var base = script.src.replace(/passkeys\.js.*$/, "");

  function decode(text) {
    var binary = atob(text.replace(/-/g, "+").replace(/_/g, "/"));
    return Uint8Array.from(binary, function (c) { return c.charCodeAt(0); });
  }
  function encode(buffer) {
    var binary = "";
    new Uint8Array(buffer).forEach(function (b) { binary += String.fromCharCode(b); });
    return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
  }
  function post(path, token, body) {
    return fetch(base + path, {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json", "X-CSRFToken": token },
      body: JSON.stringify(body || {})
    }).then(function (response) {
      return response.json().catch(function () { return {}; }).then(function (data) {
        if (!response.ok) { throw new Error(data.error || "Request failed (" + response.status + ")"); }
        return data;
      });
    });
  }

  function register(element) {
    var token = element.dataset.csrf;
    var password = document.querySelector("[data-passkey-password]");
    var name = document.querySelector("[data-passkey-name]");
    return post("register/options/", token, { password: password ? password.value : "" })
      .then(function (options) {
        options.challenge = decode(options.challenge);
        options.user.id = decode(options.user.id);
        options.excludeCredentials.forEach(function (c) { c.id = decode(c.id); });
        return navigator.credentials.create({ publicKey: options });
      })
      .then(function (credential) {
        return post("register/verify/", token, {
          name: name ? name.value : "",
          clientDataJSON: encode(credential.response.clientDataJSON),
          attestationObject: encode(credential.response.attestationObject)
        });
      })
      .then(function () { window.location.reload(); });
  }

  function login(element) {
    var token = element.dataset.csrf;
    return post("login/options/", token)
      .then(function (options) {
        options.challenge = decode(options.challenge);
        return navigator.credentials.get({ publicKey: options });
      })
      .then(function (credential) {
        var response = credential.response;
        return post("login/verify/", token, {
          id: encode(credential.rawId),
          clientDataJSON: encode(response.clientDataJSON),
          authenticatorData: encode(response.authenticatorData),
          signature: encode(response.signature),
          userHandle: response.userHandle ? encode(response.userHandle) : "",
          next: element.dataset.next || ""
        });
      })
      .then(function (data) { window.location.assign(data.redirect); });
  }

  document.querySelectorAll("[data-passkey]").forEach(function (element) {
    var action = element.dataset.passkey === "register" ? register : login;
    element.addEventListener("click", function (event) {
      event.preventDefault();
      var status = document.querySelector("[data-passkey-status]");
      if (status) { status.textContent = ""; }
      element.disabled = true;
      var run = window.PublicKeyCredential ? action(element) :
        Promise.reject(new Error("This browser does not support passkeys."));
      run.catch(function (error) {
        if (status) { status.textContent = error.message; }
      }).then(function () { element.disabled = false; });
    });
  });
})();
