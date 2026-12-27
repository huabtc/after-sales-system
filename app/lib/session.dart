import 'package:flutter/foundation.dart';

import 'api.dart';
import 'models.dart';

/// Who is signed in, and the products and fault codes they may see.
class Session extends ChangeNotifier {
  Session._();
  static final instance = Session._();

  Me? me;
  List<Named> products = [];
  List<Named> faultCodes = [];

  Future<void> load() async {
    final m = Me(await Api.instance.get('/me') as Json);
    if (!m.mustChangePassword && !m.needsTwoStep) {
      final c = await Api.instance.get('/catalog') as Json;
      products = (c['products'] as List).cast<Json>().map(Named.new).toList();
      faultCodes = (c['fault_codes'] as List).cast<Json>().map(Named.new).toList();
    }
    me = m;
    notifyListeners();
  }

  void clear() {
    me = null;
    notifyListeners();
  }

  Named? product(int id) => products.where((p) => p.id == id).firstOrNull;
  Named? faultCode(int? id) => faultCodes.where((f) => f.id == id).firstOrNull;
}
