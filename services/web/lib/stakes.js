// What depends on the temperature of each zone: the goods kept there and the orders that leave from there.

/** Goods that need cooling. The dry area has a range too, but a warm afternoon does not reach its limit. */
export function isCold(zone) {
  return zone.profile.maxC < 15;
}

const LEAVES = new Set(['AVAILABLE', 'QUARANTINE']); // rejected and expired goods have nothing left to lose

/** By zone code: units, products (most units first), owners and open orders. An order may leave from two zones. */
export function stakes(zones, balances, orders) {
  const zoneOf = new Map(balances.map((b) => [b.positionCode, b.zoneCode]));
  const out = Object.fromEntries(zones.map((z) => [z.code, { units: 0, products: new Map(), owners: new Set(), orders: [] }]));
  for (const b of balances) {
    const at = out[b.zoneCode];
    if (!at || !LEAVES.has(b.status) || b.onHand <= 0) continue;
    at.units += b.onHand;
    at.products.set(b.productName, (at.products.get(b.productName) ?? 0) + b.onHand);
    at.owners.add(b.ownerName);
  }
  for (const o of orders) {
    for (const code of new Set((o.positions ?? []).map((p) => zoneOf.get(p)))) out[code]?.orders.push(o);
  }
  for (const at of Object.values(out)) {
    at.products = [...at.products].map(([name, units]) => ({ name, units })).sort((a, b) => b.units - a.units || a.name.localeCompare(b.name));
    at.owners = [...at.owners].sort();
  }
  return out;
}
