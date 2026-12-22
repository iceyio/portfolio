---
title: Backend Concepts I Wish I Knew Earlier
date: 2026-12-23
summary: Here are six ideas that explain why a backend works fine on your laptop and falls over in production.
image: /static/posts/backend-concepts-i-wish-i-knew.webp
---

Most backend tutorials end when the app works. You build an API, connect a database, deploy it, and you're done.

But a tutorial app has one user. Many production problems only appear when lots of requests arrive together, or when something nearby gets slow. These are six ideas I wish I'd learned at the same time as REST and SQL.

## 1. Slow is more dangerous than it looks

Little's Law is one line of math:

> requests in progress = requests per second × seconds each one takes

Say your API gets 200 requests per second and each takes 0.1 seconds. On average, 20 are in progress at once.

Now a query slows down and each request takes 3 seconds. Traffic hasn't changed, but you have 600 in progress. Each one holds memory, and maybe a thread and a database connection.

This is why one slow dependency can take down a whole service. It's also why every network call needs a **timeout**, which limits how long a request can hold on to those things.

## 2. A bigger connection pool can be slower

Opening a database connection is expensive, so apps keep a small pool and reuse them. In Spring Boot, that's HikariCP, which allows [10 connections by default](https://github.com/brettwooldridge/HikariCP).

When requests start waiting for a connection, it's tempting to raise that to 200. But the database still has the same CPU and disk, and now more queries compete for them. HikariCP's [pool sizing guide](https://github.com/brettwooldridge/HikariCP/wiki/About-Pool-Sizing) describes a demo where cutting the pool from 2,048 connections to 96 took response times from about 100 ms to 2 ms.

Before changing the size, check how long each connection is held. With 10 connections held for 50 ms each, you can serve about 200 requests per second. Get that down to 10 ms and the same pool can serve 1,000.

A common mistake is calling another service inside a transaction:

```java
@Transactional
public void checkout(Order order) {
    orders.save(order);
    // holds a database connection while it waits
    paymentClient.charge(order);
}
```

Also remember that every copy of your app has its own pool. Twenty copies with 10 connections each is 200, and Postgres typically allows [100 by default](https://www.postgresql.org/docs/current/runtime-config-connection.html). A shared pooler such as PgBouncer helps here, but its transaction mode [doesn't support some session features](https://www.pgbouncer.org/features.html), so check that list first.

## 3. Retries multiply

Retrying a failed call seems harmless. The trouble starts when every layer does it.

Suppose a gateway calls an API, which calls a service, which calls a database that is down. I'm counting how many times the database gets called for one user request:

| Setup                              | Database calls |
| ---------------------------------- | -------------- |
| One layer makes 3 attempts         | 3              |
| Three layers make 3 attempts each  | 27             |
| Three layers make 3 _retries_ each | 64             |

The last row catches people out. Three retries means four attempts, because the first try counts too.

So a struggling database gets the most traffic exactly when it can handle the least. AWS recommends [retrying at a single point in the stack](https://builder.aws.com/content/3EumjoZascWd1oZiEgL8ORlv3qE/timeouts-retries-and-backoff-with-jitter), waiting longer between attempts, and adding some randomness so clients don't all retry together.

Only retry what is safe to repeat. If a payment request times out, it may still have gone through.

## 4. A cache can fail all at once

A cache protects your database until a popular entry expires. Then every request misses at the same moment, and they all run the same query. This is called a thundering herd, or cache stampede.

In a small Java test, 1,000 requests asked for the same missing key, with a pretend query that took 200 ms. The usual "check the cache, then load it" code ran the query **1,000 times**. Letting the first request load it while the others waited ran it **once**.

```java
String get(String key) {
    String cached = cache.get(key);
    if (cached != null) return cached;

    var mine = new CompletableFuture<String>();
    var existing = inFlight.putIfAbsent(key, mine);
    // someone is already loading it, so wait for them
    if (existing != null) return existing.join();

    try {
        // it may have just been loaded
        String value = cache.get(key);
        if (value == null) {
            value = loadFromDb(key);
            cache.put(key, value);
        }
        mine.complete(value);
        return value;
    } catch (RuntimeException e) {
        mine.completeExceptionally(e);
        throw e;
    } finally {
        inFlight.remove(key, mine);
    }
}
```

Here, `cache` and `inFlight` are both a `ConcurrentHashMap`. In a real project, a library like Caffeine can do this for you.

This works inside one copy of your app. With 20 copies, you could still get 20 queries, which is usually fine. It also helps to add a little randomness to expiry times, so many keys don't expire together.

## 5. You can't save to two places at once

A user signs up. You save them to the database, then send a message to a queue so another service can email them.

If the app crashes between those two steps, the user exists but the email never goes out. Swapping the order doesn't help, because you could email someone who was never saved.

The **outbox pattern** fixes this by writing both to the same database, in one transaction:

```java
@Transactional
public void register(User user) {
    users.save(user);
    outbox.save(new OutboxEvent("user.registered", user.getId()));
}
```

Either both rows are saved or neither is. A separate worker then reads the outbox table and sends the messages.

The catch is that the worker can crash after sending a message but before marking it as sent. It will then send it again. That means [messages can arrive more than once](https://microservices.io/patterns/data/transactional-outbox.html), so the receiver has to handle repeats, for example by remembering the event IDs it has already processed.

## 6. Clocks disagree

The normal system clock can be corrected while your program is running, even backwards. If you use it to time something, you can get a wrong or negative result. Java has a separate clock for this:

```java
long start = System.nanoTime();
doWork();
long elapsedMs = (System.nanoTime() - start) / 1_000_000;
```

Use `System.currentTimeMillis()` or `Instant.now()` for when something happened, and [`System.nanoTime()`](https://docs.oracle.com/en/java/javase/21/docs/api/java.base/java/lang/System.html) for how long it took.

Different servers also disagree with each other by small amounts. If two of them record events a few milliseconds apart, the timestamps can't prove which came first. When order matters, let one place decide it, such as a version number on the row that goes up with each update.

## What to check first

If you have a backend running now, start here:

1. Does every network call have a timeout?
2. Do you call other services while holding a database connection?
3. How many layers retry the same request?
4. What happens when your most popular cache key expires?
5. If the app crashes between two writes, what is left behind?
6. Do you measure durations with `nanoTime()`?
