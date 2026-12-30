window.addEventListener('load', function () {
  var root = document.getElementById('swagger-ui');
  // 공개 주소의 접두사(예: /expo). 문서 화면은 항상 <접두사>/docs 에 있다.
  var prefix = new URL(window.location.href).pathname
    .replace(/\/docs\/?$/, '')
    .replace(/\/$/, '');
  fetch('docs/config.json', { headers: { Accept: 'application/json' } })
    .then(function (res) {
      if (!res.ok) throw new Error('HTTP ' + res.status);
      return res.json();
    })
    .then(function (config) {
      document.title = config.title;
      window.ui = SwaggerUIBundle({
        urls: config.services.map(function (service) {
          return { name: service.name, url: prefix + service.url };
        }),
        'urls.primaryName': config.services[0].name,
        // 운영에서는 문서가 실제 데이터를 바꾸지 못하도록 Try it out을 끈다.
        supportedSubmitMethods: config.tryItOut
          ? ['get', 'put', 'post', 'delete', 'options', 'head', 'patch', 'trace']
          : [],
        dom_id: '#swagger-ui',
        deepLinking: true,
        presets: [SwaggerUIBundle.presets.apis, SwaggerUIStandalonePreset],
        layout: 'StandaloneLayout',
        // A service's springdoc "servers" can be its own instance address
        // (Host is rewritten when proxying). Every API call goes to the
        // gateway, so Try it out never bypasses JWT/routing nor sends a token
        // elsewhere. Spec and external $ref fetches (loadSpec) are left alone.
        // ponytail: an OAuth2 tokenUrl would be rewritten too; no service uses
        // OAuth2 flows today — exempt it here if one ever does.
        requestInterceptor: function (req) {
          if (req.loadSpec) return req;
          try {
            var url = new URL(req.url, window.location.href);
            req.url = window.location.origin + url.pathname + url.search;
          } catch (e) {
            // An unparsable URL cannot be fetched anyway; let Swagger UI report it.
          }
          return req;
        },
      });
    })
    .catch(function (err) {
      root.textContent = 'API 문서 설정을 불러오지 못했습니다: ' + err.message;
    });
});
