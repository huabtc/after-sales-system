import 'dart:io';

import 'package:aftersales_app/api.dart';
import 'package:aftersales_app/texts.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('the texts are those of the admin site', () {
    for (final l in ['zh', 'en']) {
      expect(
        File('assets/texts/$l.json').readAsStringSync(),
        File('../web/src/locales/$l.json').readAsStringSync(),
        reason: 'copy web/src/locales/$l.json to app/assets/texts',
      );
    }
  });

  test('amounts keep to what the currency allows', () {
    expect(toSmallest('12.5', 'USD'), 1250);
    expect(toSmallest('0.07', 'USD'), 7);
    expect(toSmallest('1.005', 'USD'), null);
    expect(toSmallest('1200', 'JPY'), 1200);
    expect(toSmallest('12.5', 'JPY'), null);
    for (final bad in ['', '-1', '1,5', 'abc']) {
      expect(toSmallest(bad, 'USD'), null, reason: bad);
    }
    expect(fromSmallest(7, 'USD'), '0.07');
    expect(fromSmallest(1200, 'JPY'), '1200');
    expect(currencyOf('CN-000012'), 'CNY');
  });

  test('a password never goes out unprotected', () {
    expect(Api.cleanServer(' https://service.example.com/orders '), 'https://service.example.com');
    expect(Api.cleanServer('http://localhost:8080'), 'http://localhost:8080');
    expect(Api.cleanServer('http://service.example.com'), null);
    expect(Api.cleanServer('service.example.com'), null);
  });
}
