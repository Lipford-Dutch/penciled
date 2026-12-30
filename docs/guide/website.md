# Booking on your website

There are two ways to let people book from your own site.

## A link or a button

The simplest way. Link a button on your site to your booking page, or to one
service:

```
https://book.example.com
https://book.example.com/intro-call
```

Your link is on the dashboard, under **Public booking link**. Nothing needs to
be set up for this.

## The booking page inside your own page

This shows the calendar on your site, so people do not leave it.

You need penciled on the internet at an `https://` address: see
[Put it on the internet](../install.md#9-put-it-on-the-internet). Check that
**Settings → Business → Public booking address** has that address, because the
code you copy uses it.

1. Open **Settings → Brand & embed**.
2. Under **Embed on your website**, type your site's address, such as
   `https://www.example.com`. Leave off any page after it. If your site also
   opens without `www`, add that address on a second line.
3. Press **Save brand and embed settings**. You see **Brand and embed settings
   saved.**
4. Under **Embed code**, copy the code for **All services** or for one service.
5. In your website builder, add a block for custom HTML to the page. It is
   often called **HTML**, **Code** or **Embed**. Paste the code into it and
   publish.
6. Open the page on your site. You see your services, or the calendar of the
   one you chose.

Make a test booking there. It works as it does on your booking page, without
your logo and the links to other pages.

### If it does not show

| What you see | What to do |
|---|---|
| An empty box, or a message that the page refused to connect | Compare the address in your browser with the one you typed in step 2. `https://example.com` and `https://www.example.com` are different, and so are `http` and `https`. |
| A box that scrolls instead of growing | Your website builder removed the second part of the code, which sets the height. Change `height:600px` in the first part to a larger number. |
| No code for a service | The service is paused or archived. **Resume** it under **Services**. |
| The code starts with `http://127.0.0.1` | Set your **Public booking address** first, then copy the code again. |

## Fill in the form for them

If your site already knows who the visitor is, a link can carry their details:

```
https://book.example.com/intro-call?name=Ann%20Lee&email=ann@example.com
```

For a visit you can add `phone` and `postal`. Write a space as `%20`. They can
still change everything, and nothing is booked until they press **Confirm
booking**. The details are in
[Prefilling the booking form](../config.md#prefilling-the-booking-form).
