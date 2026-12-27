// Views of the server's JSON. The admin site's api.ts describes the same shapes.

typedef Json = Map<String, dynamic>;

List<Json> _list(Object? v) => (v as List).cast<Json>();

extension type Me(Json j) {
  String get login => j['login'] as String;
  String get name => j['name'] as String;
  bool get mustChangePassword => j['must_change_password'] as bool;
  bool get twoStep => j['two_step'] as bool;
  bool get needsTwoStep => j['needs_two_step'] as bool;
}

extension type Named(Json j) {
  int get id => j['id'] as int;
  String get code => j['code'] as String;
  String get name => j['name'] as String;
  String get nameEn => j['name_en'] as String;
  bool get active => j['active'] as bool;
  int get productId => j['product_id'] as int; // fault codes only
  bool get hasSerial => j['has_serial'] as bool; // products only
}

extension type Customer(Json j) {
  String get name => j['name'] as String;
  String get phone => j['phone'] as String;
  String get address => j['address'] as String;
}

extension type Order(Json j) {
  int get id => j['id'] as int;
  String get number => j['number'] as String;
  int get productId => j['product_id'] as int;
  String get orgName => j['org_name'] as String;
  String get serial => j['serial'] as String;
  String get mode => j['mode'] as String;
  String get cover => j['cover'] as String;
  String get purchaseDate => j['purchase_date'] as String;
  String get warrantyUntil => j['warranty_until'] as String;
  String get status => j['status'] as String;
  String? get outcome => j['outcome'] as String?;
  String get fault => j['fault'] as String;
  int? get quoteAmount => j['quote_amount'] as int?;
  String? get quoteCurrency => j['quote_currency'] as String?;
  int get version => j['version'] as int;
  Customer? get customer => j['customer'] == null ? null : Customer(j['customer'] as Json);
}

extension type RepairRecord(Json j) {
  int? get faultCodeId => j['fault_code_id'] as int?;
  String get machineCode => j['machine_code'] as String;
  String get checks => j['checks'] as String;
  String get cause => j['cause'] as String;
  String get action => j['action'] as String;
  int? get minutes => j['minutes'] as int?;
}

/// A part on an order, or one in stock that could go on it.
extension type Part(Json j) {
  int get partId => j['part_id'] as int;
  String get code => j['code'] as String;
  String get name => j['name'] as String;
  String get nameEn => j['name_en'] as String;
  String get unit => j['unit'] as String;
  int get orgId => j['org_id'] as int;
  String get orgName => j['org_name'] as String;
  String get condition => j['condition'] as String;
  int get quantity => j['quantity'] as int;
  bool get consumable => j['kind'] == 'consumable'; // on an order only
  bool get fits => j['fits'] as bool; // in stock only
  String get key => '$partId-$orgId-$condition';
}

extension type OldPart(Json j) {
  int get id => j['id'] as int;
  String get number => j['number'] as String;
  int get partId => j['part_id'] as int;
  String get code => j['code'] as String;
  String get name => j['name'] as String;
  String get nameEn => j['name_en'] as String;
  int get quantity => j['quantity'] as int;
  String get status => j['status'] as String;
  String get note => j['note'] as String;
}

extension type Photo(Json j) {
  int get id => j['id'] as int;
  String get stage => j['stage'] as String;
}

extension type Event(Json j) {
  String get at => j['at'] as String;
  String? get user => j['user'] as String?;
  String get action => j['action'] as String;
  String? get from => j['from'] as String?;
  String? get to => j['to'] as String?;
  String get note => j['note'] as String;
}

extension type OrderDetail(Json j) {
  Order get order => Order(j['order'] as Json);
  RepairRecord? get record => j['record'] == null ? null : RepairRecord(j['record'] as Json);
  List<Part> get parts => _list(j['parts']).map(Part.new).toList();
  List<OldPart> get oldParts => _list(j['old_parts']).map(OldPart.new).toList();
  List<Photo> get photos => _list(j['photos']).map(Photo.new).toList();
  List<Event> get events => _list(j['events']).map(Event.new).toList();
  bool may(String action) => (j['actions'] as List).contains(action);
  String get nextTo => j['next_to'] as String;
  String get blocked => j['blocked'] as String;
}

/// Parts put in whose old part is not registered, with how many are open.
/// The admin site's gaps.ts has the same rules, and the server checks again.
List<(Part, int)> unregistered(List<Part> parts, List<OldPart> old) {
  final open = <int, (Part, int)>{};
  for (final p in parts.where((p) => !p.consumable)) {
    open[p.partId] = (p, (open[p.partId]?.$2 ?? 0) + p.quantity);
  }
  for (final o in old) {
    if (open[o.partId] case (final p, final n)) open[o.partId] = (p, n - o.quantity);
  }
  return [
    for (final x in open.values)
      if (x.$2 > 0) x,
  ];
}

/// What is missing before inspection once the record is complete.
String gapAfterRecord(OrderDetail d) {
  if (!d.photos.any((p) => p.stage == 'before')) return 'needs_before_photo';
  if (!d.photos.any((p) => p.stage == 'after')) return 'needs_after_photo';
  return unregistered(d.parts, d.oldParts).isEmpty ? '' : 'needs_old_parts';
}
