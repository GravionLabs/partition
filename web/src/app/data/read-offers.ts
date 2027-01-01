/** What the flow of an item knows; a dispatcher of an older release sends none of it. */
export interface ReadOffers {
  can_take_over?: boolean;
  can_give_back?: boolean;
  /** Try to solve a handed-over item. */
  can_solve?: boolean;
}
