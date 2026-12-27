import 'package:flutter/foundation.dart';
import 'package:flutter/semantics.dart';
import 'package:material_ui/material_ui.dart';

import 'api.dart';
import 'screens/orders.dart';
import 'screens/sign_in.dart';
import 'session.dart';
import 'texts.dart';
import 'ui.dart';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  // Screen readers in a browser get nothing from a canvas without this.
  if (kIsWeb) SemanticsBinding.instance.ensureSemantics();
  await Texts.instance.load();
  await Api.instance.load();
  runApp(const AfterSalesApp());
}

class AfterSalesApp extends StatefulWidget {
  const AfterSalesApp({super.key});

  @override
  State<AfterSalesApp> createState() => _AfterSalesAppState();
}

class _AfterSalesAppState extends State<AfterSalesApp> {
  final _navigator = GlobalKey<NavigatorState>();
  bool _ready = false;

  @override
  void initState() {
    super.initState();
    Api.instance.onSignedOut = () {
      _navigator.currentState?.popUntil((r) => r.isFirst);
      Session.instance.clear();
    };
    _start();
  }

  Future<void> _start() async {
    try {
      if (Api.instance.server.isNotEmpty) await Session.instance.load();
    } on ApiError {
      // Not signed in, or no network: the sign-in page says which when used.
    }
    if (mounted) setState(() => _ready = true);
  }

  Widget _home() {
    final me = Session.instance.me;
    if (!_ready) return const Scaffold(body: Center(child: CircularProgressIndicator()));
    if (me == null) return const SignInScreen();
    if (me.mustChangePassword) return const PasswordScreen(first: true);
    if (me.needsTwoStep) return const TwoStepScreen(first: true);
    return const OrdersScreen();
  }

  @override
  Widget build(BuildContext context) => ListenableBuilder(
    listenable: Listenable.merge([Texts.instance, Session.instance]),
    builder: (context, _) => MaterialApp(
      navigatorKey: _navigator,
      title: t('app'),
      theme: theme(),
      locale: Locale(Texts.instance.language),
      supportedLocales: const [Locale('zh'), Locale('en')],
      localizationsDelegates: GlobalMaterialLocalizations.delegates,
      home: _home(),
    ),
  );
}
