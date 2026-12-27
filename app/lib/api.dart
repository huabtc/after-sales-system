import 'dart:async';
import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:http/http.dart' as http;
import 'package:shared_preferences/shared_preferences.dart';

/// A problem the server named. The code is translated for the user.
class ApiError implements Exception {
  ApiError(this.status, this.code, [this.field = '']);
  final int status;
  final String code;
  final String field;

  @override
  String toString() => 'ApiError($status, $code, $field)';
}

/// Talks to the server. A browser keeps the session in a cookie that scripts
/// cannot read; an installed app keeps a token in the phone's secure storage.
class Api {
  Api({http.Client? client, this.inBrowser = kIsWeb}) : _client = client ?? http.Client();

  static Api instance = Api();
  static const _store = FlutterSecureStorage();
  static const _built = String.fromEnvironment('SERVER');

  final http.Client _client;
  final bool inBrowser;
  String server = _built;
  String? _token;
  void Function() onSignedOut = () {};

  /// Whether the user has to say where the server is.
  bool get asksServer => !inBrowser && _built.isEmpty;

  Future<void> load() async {
    if (inBrowser) {
      server = Uri.base.origin;
      return;
    }
    if (asksServer) server = (await SharedPreferences.getInstance()).getString('server') ?? '';
    _token = await _store.read(key: 'token');
  }

  /// The address without a path, or null when it would send the password unprotected.
  static String? cleanServer(String text) {
    final u = Uri.tryParse(text.trim());
    if (u == null || u.host.isEmpty) return null;
    final local = u.host == 'localhost' || u.host == '10.0.2.2'; // this machine, seen from the emulator
    return u.scheme == 'https' || (u.scheme == 'http' && local) ? u.origin : null;
  }

  Future<void> signIn(String login, String password, String code) async {
    final out = await post('/login', {'login': login, 'password': password, 'code': code, 'app': !inBrowser});
    if (inBrowser) return;
    _token = (out as Map)['token'] as String;
    await _store.write(key: 'token', value: _token);
    if (asksServer) await (await SharedPreferences.getInstance()).setString('server', server);
  }

  Future<void> signOut() async {
    try {
      await post('/logout');
    } finally {
      await forget();
    }
  }

  Future<void> forget() async {
    _token = null;
    if (!inBrowser) await _store.delete(key: 'token');
  }

  Uri _uri(String path) => Uri.parse('$server/api$path');
  Map<String, String> get _auth => {if (_token != null) 'Authorization': 'Bearer $_token'};

  Future<dynamic> get(String path) => _send('GET', path);
  Future<dynamic> post(String path, [Object? body]) => _send('POST', path, body);
  Future<dynamic> put(String path, Object body) => _send('PUT', path, body);

  Future<dynamic> _send(String method, String path, [Object? body]) async {
    final r = http.Request(method, _uri(path))..headers.addAll(_auth);
    if (body != null) {
      r.headers['Content-Type'] = 'application/json';
      r.body = jsonEncode(body);
    }
    final res = await _finish(r, path, const Duration(seconds: 30));
    return res.bodyBytes.isEmpty ? null : jsonDecode(utf8.decode(res.bodyBytes));
  }

  Future<Uint8List> bytes(String path) async =>
      (await _finish(http.Request('GET', _uri(path))..headers.addAll(_auth), path, const Duration(minutes: 2))).bodyBytes;

  Future<void> upload(String path, Map<String, String> fields, Uint8List file) async {
    final r = http.MultipartRequest('POST', _uri(path))
      ..headers.addAll(_auth)
      ..fields.addAll(fields)
      ..files.add(http.MultipartFile.fromBytes('file', file, filename: 'photo'));
    await _finish(r, path, const Duration(minutes: 3));
  }

  Future<http.Response> _finish(http.BaseRequest r, String path, Duration limit) async {
    final http.Response res;
    try {
      res = await _client.send(r).then(http.Response.fromStream).timeout(limit);
    } on http.ClientException {
      throw ApiError(0, 'offline');
    } on TimeoutException {
      throw ApiError(0, 'offline');
    }
    if (res.statusCode < 300) return res;
    if (res.statusCode == 401 && path != '/login') {
      await forget();
      onSignedOut();
    }
    try {
      final e = jsonDecode(res.body) as Map;
      throw ApiError(res.statusCode, e['code'] as String, e['field'] as String? ?? '');
    } on FormatException {
      throw ApiError(res.statusCode, 'internal'); // a proxy's page, not our server's answer
    }
  }
}
