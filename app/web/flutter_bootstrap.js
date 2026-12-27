{{flutter_js}}
{{flutter_build_config}}

// Fonts come from this server, because Google's are not reachable everywhere.
_flutter.loader.load({ config: { fontFallbackBaseUrl: new URL('fonts/', document.baseURI).href } });
