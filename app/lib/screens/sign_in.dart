import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';
import 'package:url_launcher/url_launcher.dart';

import '../api.dart';
import '../models.dart';
import '../session.dart';
import '../texts.dart';
import '../ui.dart';

/// The narrow page that sign-in, password and two-step share.
class _Page extends StatelessWidget {
  const _Page({required this.title, required this.children, this.first = true});
  final String title;
  final List<Widget> children;

  /// Whether the page stands alone, before the orders can be opened.
  final bool first;

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(
      title: Text(title),
      actions: [
        if (first)
          TextButton(
            onPressed: Texts.instance.toggle,
            child: Text(t('switch'), style: const TextStyle(color: Colors.white)),
          ),
      ],
    ),
    body: SafeArea(
      child: Center(
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 480),
          child: ListView(
            padding: const EdgeInsets.all(16),
            children: [AutofillGroup(child: Section(children: children))],
          ),
        ),
      ),
    ),
  );
}

class SignInScreen extends StatefulWidget {
  const SignInScreen({super.key});

  @override
  State<SignInScreen> createState() => _SignInScreenState();
}

class _SignInScreenState extends State<SignInScreen> with Task {
  final _server = TextEditingController(text: Api.instance.server);
  final _login = TextEditingController();
  final _password = TextEditingController();
  final _code = TextEditingController();
  final _codeFocus = FocusNode();
  bool _askCode = false;

  @override
  void dispose() {
    for (final c in [_server, _login, _password, _code]) {
      c.dispose();
    }
    _codeFocus.dispose();
    super.dispose();
  }

  Future<void> _submit() => run(() async {
    if (Api.instance.asksServer) {
      final server = Api.cleanServer(_server.text);
      if (server == null) throw ApiError(0, 'bad_server');
      Api.instance.server = server;
    }
    try {
      await Api.instance.signIn(_login.text, _password.text, _code.text);
    } on ApiError catch (e) {
      if (e.code != 'code_required') rethrow;
      setState(() => _askCode = true);
      _codeFocus.requestFocus();
      return;
    }
    TextInput.finishAutofillContext();
    await Session.instance.load();
  });

  @override
  Widget build(BuildContext context) => _Page(
    title: t('app'),
    children: [
      if (Api.instance.asksServer)
        TextField(
          controller: _server,
          keyboardType: TextInputType.url,
          autocorrect: false,
          decoration: InputDecoration(labelText: t('mobile.server'), helperText: t('mobile.serverHint'), helperMaxLines: 2),
        ),
      TextField(
        controller: _login,
        autocorrect: false,
        autofillHints: const [AutofillHints.username],
        textInputAction: TextInputAction.next,
        decoration: InputDecoration(labelText: t('field.login')),
      ),
      TextField(
        controller: _password,
        obscureText: true,
        autofillHints: const [AutofillHints.password],
        onSubmitted: (_) => _submit(),
        decoration: InputDecoration(labelText: t('field.password')),
      ),
      if (_askCode)
        TextField(
          controller: _code,
          focusNode: _codeFocus,
          autocorrect: false,
          autofillHints: const [AutofillHints.oneTimeCode],
          onSubmitted: (_) => _submit(),
          decoration: InputDecoration(labelText: t('field.signCode')),
        ),
      if (error.isNotEmpty) Notice(error, bad: true),
      FilledButton(onPressed: busy ? null : _submit, child: Text(t('login'))),
    ],
  );
}

class PasswordScreen extends StatefulWidget {
  const PasswordScreen({super.key, this.first = false});
  final bool first;

  @override
  State<PasswordScreen> createState() => _PasswordScreenState();
}

class _PasswordScreenState extends State<PasswordScreen> with Task {
  final _current = TextEditingController();
  final _fresh = TextEditingController();

  @override
  void dispose() {
    _current.dispose();
    _fresh.dispose();
    super.dispose();
  }

  Future<void> _save() async {
    final ok = await run(() async {
      await Api.instance.post('/me/password', {'current': _current.text, 'new': _fresh.text});
      TextInput.finishAutofillContext();
      await Session.instance.load();
    });
    if (ok && mounted && !widget.first) Navigator.pop(context);
  }

  @override
  Widget build(BuildContext context) => _Page(
    title: t('password_.title'),
    first: widget.first,
    children: [
      if (widget.first) Notice(t('password_.first')),
      TextField(
        controller: _current,
        obscureText: true,
        autofillHints: const [AutofillHints.password],
        decoration: InputDecoration(labelText: t('field.current')),
      ),
      TextField(
        controller: _fresh,
        obscureText: true,
        autofillHints: const [AutofillHints.newPassword],
        decoration: InputDecoration(labelText: t('field.new')),
      ),
      if (error.isNotEmpty) Notice(error, bad: true),
      FilledButton(onPressed: busy ? null : _save, child: Text(t('save'))),
    ],
  );
}

/// Links an authenticator app, which usually sits on this same phone, so there
/// is a link and a key instead of a picture to scan.
class TwoStepScreen extends StatefulWidget {
  const TwoStepScreen({super.key, this.first = false});
  final bool first;

  @override
  State<TwoStepScreen> createState() => _TwoStepScreenState();
}

class _TwoStepScreenState extends State<TwoStepScreen> with Task {
  final _password = TextEditingController();
  final _code = TextEditingController();
  Json? _secret;
  List<String>? _recovery;

  @override
  void dispose() {
    _password.dispose();
    _code.dispose();
    super.dispose();
  }

  Future<void> _start() => run(() async {
    _secret = await Api.instance.post('/me/two-step', {'password': _password.text, 'code': _code.text}) as Json;
    _password.clear();
    _code.clear();
  });

  Future<void> _confirm() => run(() async {
    final out = await Api.instance.post('/me/two-step/confirm', {'code': _code.text}) as Json;
    _recovery = (out['recovery_codes'] as List).cast<String>();
  });

  Future<void> _finish() async {
    final ok = await run(Session.instance.load);
    if (ok && mounted && !widget.first) Navigator.pop(context);
  }

  Future<void> _open() async {
    if (!await tryLaunch(Uri.parse(_secret!['uri'] as String)) && mounted) setState(() => error = t('mobile.noAuth'));
  }

  Widget _copy(String text) => OutlinedButton(
    onPressed: () async {
      await Clipboard.setData(ClipboardData(text: text));
      if (mounted) ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(t('mobile.copied'))));
    },
    child: Text(t('mobile.copy')),
  );

  @override
  Widget build(BuildContext context) {
    final on = Session.instance.me?.twoStep ?? false;
    final failure = [if (error.isNotEmpty) Notice(error, bad: true)];
    const mono = TextStyle(fontSize: 17, fontWeight: FontWeight.w600, letterSpacing: 1);
    final List<Widget> children;
    if (_recovery case final codes?) {
      children = [
        Text(t('twoStep.recovery')),
        SelectableText(codes.join('\n'), style: mono),
        _copy(codes.join('\n')),
        ...failure,
        FilledButton(onPressed: busy ? null : _finish, child: Text(t('twoStep.saved'))),
      ];
    } else if (_secret case final secret?) {
      final key = secret['key'] as String;
      children = [
        Text(t('mobile.linkPhone')),
        FilledButton(onPressed: _open, child: Text(t('mobile.openAuth'))),
        SelectableText(key.replaceAllMapped(RegExp('.{4}'), (m) => '${m[0]} ').trim(), style: mono),
        _copy(key),
        TextField(
          controller: _code,
          keyboardType: TextInputType.number,
          autofillHints: const [AutofillHints.oneTimeCode],
          decoration: InputDecoration(labelText: t('field.code6')),
        ),
        ...failure,
        FilledButton(onPressed: busy ? null : _confirm, child: Text(t('twoStep.confirm'))),
      ];
    } else {
      children = [
        if (widget.first) Notice(t('twoStep.first')),
        Text(t(on ? 'twoStep.on' : 'twoStep.intro')),
        TextField(
          controller: _password,
          obscureText: true,
          autofillHints: const [AutofillHints.password],
          decoration: InputDecoration(labelText: t('field.password')),
        ),
        if (on)
          TextField(
            controller: _code,
            autocorrect: false,
            decoration: InputDecoration(labelText: t('twoStep.current')),
          ),
        ...failure,
        FilledButton(onPressed: busy ? null : _start, child: Text(t('twoStep.start'))),
      ];
    }
    return _Page(title: t('twoStep.title'), first: widget.first, children: children);
  }
}

/// Opens another app, and answers false instead of failing when there is none.
Future<bool> tryLaunch(Uri uri) async {
  try {
    return await launchUrl(uri, mode: LaunchMode.externalApplication);
  } on PlatformException {
    return false;
  }
}
