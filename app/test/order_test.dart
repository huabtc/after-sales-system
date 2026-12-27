import 'dart:convert';

import 'package:aftersales_app/api.dart';
import 'package:aftersales_app/models.dart';
import 'package:aftersales_app/screens/order.dart';
import 'package:aftersales_app/screens/sign_in.dart';
import 'package:aftersales_app/session.dart';
import 'package:aftersales_app/texts.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';

/// Answers like the server, and remembers what was sent.
class FakeServer {
  FakeServer(this.answers);
  final Map<String, Object? Function(Json body)> answers;
  final sent = <(String, Json)>[];

  Api get api => Api(
    inBrowser: true,
    client: MockClient((r) async {
      final route = '${r.method} ${r.url.path.substring(4)}';
      final body = r.body.isEmpty ? <String, dynamic>{} : jsonDecode(r.body) as Json;
      if (r.method != 'GET') sent.add((route, body));
      final Object? out;
      try {
        out = (answers[route] ?? (_) => throw ApiError(404, 'not_found'))(body);
      } on ApiError catch (e) {
        return http.Response(jsonEncode({'code': e.code, 'field': e.field}), e.status);
      }
      return out == null ? http.Response('', 204) : http.Response.bytes(utf8.encode(jsonEncode(out)), 200);
    }),
  )..server = 'http://test';
}

Json part({int quantity = 1, String kind = 'part', String condition = 'new'}) => {
  'part_id': 5,
  'code': 'P-1',
  'name': 'Sensor',
  'name_en': '',
  'unit': 'pc',
  'org_id': 2,
  'org_name': 'Center',
  'condition': condition,
  'quantity': quantity,
  'kind': kind, //
};
Json old({int quantity = 1}) => {
  'id': 9,
  'number': 'J-000001',
  'part_id': 5,
  'code': 'P-1',
  'name': 'Sensor',
  'name_en': '',
  'quantity': quantity,
  'status': 'judge',
  'note': '',
};

Json detail({List<Json> parts = const [], List<Json> oldParts = const [], int version = 3}) => {
  'order': {
    'id': 1,
    'number': 'US-000001',
    'product_id': 7,
    'org_name': 'Center',
    'serial': 'SN-1',
    'mode': 'onsite',
    'cover': 'warranty',
    'purchase_date': '2026-06-01', //
    'warranty_until': '2027-06-01', 'status': 'repair', 'outcome': null, 'fault': 'no heat', 'quote_amount': null, 'quote_currency': null, 'version': version,
    'customer': {'name': 'Sample Person', 'phone': '555-0100', 'address': '1 Sample Street'},
  },
  'record': null, 'parts': parts, 'old_parts': oldParts, 'photos': <Json>[], 'events': <Json>[], //
  'actions': ['record', 'parts', 'advance'], 'next_to': 'qc', 'blocked': 'needs_record',
};

Future<void> show(WidgetTester tester, Widget screen) async {
  tester.view.physicalSize = const Size(400, 5000);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.reset);
  await tester.pumpWidget(MaterialApp(home: screen));
  await tester.pumpAndSettle();
}

void main() {
  setUp(() async {
    TestWidgetsFlutterBinding.ensureInitialized();
    await Texts.instance.use('en');
    Session.instance.faultCodes = [
      Named({'id': 4, 'product_id': 7, 'code': 'E03', 'name': 'Heating', 'name_en': '', 'active': true}),
    ];
  });

  test('every replaced part needs its old one registered', () {
    final parts = [Part(part(quantity: 2)), Part(part(condition: 'refurb')), Part(part(quantity: 5, kind: 'consumable')..['part_id'] = 6)];
    expect(unregistered(parts, []).single.$2, 3);
    expect(unregistered(parts, [OldPart(old(quantity: 2))]).single.$2, 1);
    expect(unregistered(parts, [OldPart(old(quantity: 3))]), isEmpty);
  });

  testWidgets('typed text survives somebody else changing the order', (tester) async {
    var version = 3;
    final server = FakeServer({
      'GET /orders/1': (_) => detail(version: version),
      'PUT /orders/1/record': (body) {
        if (body['version'] == version) return null;
        throw ApiError(409, 'stale');
      },
    });
    Api.instance = server.api;
    await show(tester, const OrderScreen(1));
    version = 4;
    await tester.enterText(find.widgetWithText(TextField, t('field.cause')), 'burnt plug');
    await tester.pump();
    await tester.tap(find.text(t('save')));
    await tester.pumpAndSettle();
    expect(find.text(t('error.stale')), findsOneWidget);
    expect(find.text('burnt plug'), findsOneWidget);
    await tester.tap(find.text(t('save')));
    await tester.pumpAndSettle();
    expect(server.sent.last.$2, containsPair('version', 4));
    expect(server.sent.last.$2, containsPair('cause', 'burnt plug'));
  });

  testWidgets('asks before throwing typed text away', (tester) async {
    Api.instance = FakeServer({'GET /orders/1': (_) => detail()}).api;
    await show(
      tester,
      Builder(
        builder: (c) => TextButton(
          onPressed: () => Navigator.push(c, MaterialPageRoute<void>(builder: (_) => const OrderScreen(1))),
          child: const Text('open'),
        ),
      ),
    );
    await tester.tap(find.text('open'));
    await tester.pumpAndSettle();
    await tester.enterText(find.widgetWithText(TextField, t('field.cause')), 'burnt plug');
    await tester.pump();
    await tester.pageBack();
    await tester.pumpAndSettle();
    await tester.tap(find.text(t('mobile.leaveNo')));
    await tester.pumpAndSettle();
    expect(find.text('burnt plug'), findsOneWidget);
    await tester.pageBack();
    await tester.pumpAndSettle();
    await tester.tap(find.text(t('mobile.leaveYes')));
    await tester.pumpAndSettle();
    expect(find.text('open'), findsOneWidget);
  });

  testWidgets('registers the old part that was handed in', (tester) async {
    final done = <Json>[];
    final server = FakeServer({
      'GET /orders/1': (_) => detail(parts: [part(quantity: 2)], oldParts: done),
      'POST /orders/1/old-parts': (body) {
        done.add(old(quantity: body['quantity'] as int));
        return null;
      },
    });
    Api.instance = server.api;
    await show(tester, const OrderScreen(1));
    expect(find.text(t('old.missing', {'n': 2})), findsOneWidget);
    await tester.tap(find.text(t('old.register')));
    await tester.pumpAndSettle();
    expect(server.sent.single.$2, {'version': 3, 'part_id': 5, 'quantity': 2, 'status': 'judge', 'note': ''});
    expect(find.text(t('oldStatus.judge')), findsOneWidget);
    expect(find.text(t('old.register')), findsNothing);
  });

  testWidgets('parts that were found stay after scrolling away', (tester) async {
    Api.instance = FakeServer({
      'GET /orders/1': (_) => detail(),
      'GET /orders/1/available': (_) => [part(quantity: 8)..['fits'] = true],
    }).api;
    await show(tester, const OrderScreen(1));
    await tester.tap(find.descendant(of: find.widgetWithText(TextField, t('stock.search')), matching: find.byType(IconButton)));
    await tester.pumpAndSettle();
    tester.view.physicalSize = const Size(400, 500);
    await tester.pumpAndSettle();
    final page = find.byType(Scrollable).first;
    await tester.drag(page, const Offset(0, -5000));
    await tester.pumpAndSettle();
    await tester.drag(page, const Offset(0, 5000));
    await tester.pumpAndSettle();
    expect(find.text(t('order.addPart')), findsOneWidget);
  });

  testWidgets('asks for the code only when the account needs one', (tester) async {
    final server = FakeServer({'POST /login': (body) => throw ApiError(401, body['code'] == '' ? 'code_required' : 'bad_code')});
    Api.instance = server.api;
    await show(tester, const SignInScreen());
    final code = find.widgetWithText(TextField, t('field.signCode'));
    expect(code, findsNothing);
    await tester.tap(find.widgetWithText(FilledButton, t('login')));
    await tester.pumpAndSettle();
    expect(code, findsOneWidget);
    expect(find.text(t('error.code_required')), findsNothing);
    await tester.enterText(code, '123456');
    await tester.tap(find.widgetWithText(FilledButton, t('login')));
    await tester.pumpAndSettle();
    expect(find.text(t('error.bad_code')), findsOneWidget);
  });
}
