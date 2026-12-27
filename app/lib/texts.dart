import 'dart:convert';

import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'api.dart';

/// The texts of the admin site, copied to assets/texts, so both say the same.
class Texts extends ChangeNotifier {
  Texts._();
  static final instance = Texts._();

  String language = 'en';
  Map<String, dynamic> _all = {};

  Future<void> load() async {
    final saved = (await SharedPreferences.getInstance()).getString('language');
    await use(saved ?? WidgetsBinding.instance.platformDispatcher.locale.languageCode);
  }

  Future<void> use(String code) async {
    language = code == 'zh' ? 'zh' : 'en';
    _all = jsonDecode(await rootBundle.loadString('assets/texts/$language.json')) as Map<String, dynamic>;
    notifyListeners();
  }

  Future<void> toggle() async {
    await use(language == 'zh' ? 'en' : 'zh');
    await (await SharedPreferences.getInstance()).setString('language', language);
  }

  String? find(String key) {
    Object? at = _all;
    for (final part in key.split('.')) {
      at = at is Map ? at[part] : null;
    }
    return at is String ? at : null;
  }
}

/// The text for [key], with {name} replaced by the values given.
String t(String key, [Map<String, Object> values = const {}]) {
  var text = Texts.instance.find(key) ?? key;
  values.forEach((k, v) => text = text.replaceAll('{$k}', '$v'));
  return text;
}

String pick(String name, String nameEn) => Texts.instance.language == 'en' && nameEn.isNotEmpty ? nameEn : name;

String codeText(String code) => Texts.instance.find('error.$code') ?? t('error.internal');

String errorText(Object e) {
  if (e is! ApiError) return t('error.internal');
  final field = Texts.instance.find('field.${e.field.replaceFirst('customer.', '')}');
  return e.field.isEmpty || field == null ? codeText(e.code) : '$field: ${codeText(e.code)}';
}

String dateTime(String iso) {
  final d = DateTime.parse(iso).toLocal();
  String two(int n) => '$n'.padLeft(2, '0');
  return '${d.year}-${two(d.month)}-${two(d.day)} ${two(d.hour)}:${two(d.minute)}';
}

const _currencies = {'US': 'USD', 'CN': 'CNY', 'JP': 'JPY', 'IT': 'EUR'};

/// Order numbers start with the country, which decides the currency.
String currencyOf(String orderNumber) => _currencies[orderNumber.split('-').first] ?? 'USD';

int _digits(String currency) => currency == 'JPY' ? 0 : 2;

/// Amounts travel in the smallest unit: cents, or whole yen. Null when the
/// text is not an amount, or finer than the currency allows.
int? toSmallest(String text, String currency) {
  final m = RegExp(r'^(\d{1,9})(?:\.(\d+))?$').firstMatch(text.trim());
  final digits = _digits(currency);
  final fraction = m?.group(2) ?? '';
  if (m == null || fraction.length > digits) return null;
  return int.parse(m.group(1)! + fraction.padRight(digits, '0'));
}

String fromSmallest(int amount, String currency) {
  final digits = _digits(currency);
  final s = '$amount'.padLeft(digits + 1, '0');
  return digits == 0 ? s : '${s.substring(0, s.length - digits)}.${s.substring(s.length - digits)}';
}

String money(int amount, String currency) => '$currency ${fromSmallest(amount, currency)}';
