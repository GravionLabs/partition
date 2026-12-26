import type { ActivatedRoute, Router } from "@angular/router";
import type { HxMenuItem } from "@gravionlabs/helix-ui";

/** The pages of the app by the first part of their address, as the way back names them. */
const pages: Record<string, string> = {
  "": "Control room",
  board: "Board",
  items: "Items",
  workers: "Workers",
  releases: "Releases",
  dashboard: "Dashboard",
  settings: "Settings",
};

/**
 * The page shown before this one, with the parameters of its address; the control room after a
 * direct visit.
 */
export function wayBack(router: Router, route: ActivatedRoute, here: string): HxMenuItem {
  const navigation = router.currentNavigation() ?? router.lastSuccessfulNavigation();
  const from = navigation?.previousNavigation?.finalUrl;
  const path = from?.toString().split(/[?#]/)[0] ?? "";
  let label = "Control room";
  let link = router.createUrlTree(["/"], {
    queryParams: route.snapshot.queryParams,
  });
  // The same item again, as after a link to one of its entries, is not a way back.
  if (from && path !== here) {
    const [, first = "", , , number] = path.split("/");
    if (Object.hasOwn(pages, first)) {
      label = first === "items" && number ? `#${number}` : pages[first];
      link = from;
    }
  }
  // hx-breadcrumb hands this to routerLink, which also takes a UrlTree; it passes no queryParams.
  return { label, routerLink: link as unknown as string };
}
